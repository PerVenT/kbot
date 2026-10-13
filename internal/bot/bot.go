package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	telebot "gopkg.in/telebot.v4"

	"kbot/internal/auth"
	"kbot/internal/logstream"
	"kbot/internal/ui"
)

const requestTimeout = 30 * time.Second

// StreamSource opens a followed container log (implemented by *k8s.Service).
type StreamSource interface {
	StreamLogs(ctx context.Context, token, ns, pod, container string) (io.ReadCloser, error)
}

type Bot struct {
	tb    *telebot.Bot
	core  *Core
	logs  *logstream.Manager
	src   StreamSource
	log   *slog.Logger
	token string
}

// redact removes the bot token from text that may reach logs: telebot's HTTP
// errors embed the request URL, which contains it.
func redact(s, token string) string {
	if token == "" {
		return s
	}
	return strings.ReplaceAll(s, token, "<token>")
}

func New(token string, core *Core, logs *logstream.Manager, src StreamSource, log *slog.Logger) (*Bot, error) {
	b := &Bot{core: core, logs: logs, src: src, log: log, token: token}
	tb, err := telebot.NewBot(telebot.Settings{
		Token:     token,
		Poller:    &telebot.LongPoller{Timeout: 10 * time.Second},
		ParseMode: telebot.ModeHTML,
		OnError: func(err error, _ telebot.Context) {
			log.Error("telegram handler error", "error", redact(err.Error(), token))
		},
	})
	if err != nil {
		return nil, fmt.Errorf("telegram: %s", redact(err.Error(), token))
	}
	b.tb = tb
	core.OnLogin = b.onLogin
	core.StartLive = b.startLive
	core.StopLive = logs.Stop

	tb.Use(privateOnly)
	tb.Handle("/start", b.onStart)
	tb.Handle(telebot.OnCallback, b.onCallback)
	return b, nil
}

func (b *Bot) Run()  { b.tb.Start() }
func (b *Bot) Stop() { b.tb.Stop() }

// privateOnly drops everything outside a private chat: the bot shows cluster
// data and must never answer in a group.
func privateOnly(next telebot.HandlerFunc) telebot.HandlerFunc {
	return func(c telebot.Context) error {
		if ch := c.Chat(); ch == nil || ch.Type != telebot.ChatPrivate {
			return nil
		}
		return next(c)
	}
}

func userOf(c telebot.Context) User {
	return User{ID: c.Sender().ID, LangCode: c.Sender().LanguageCode}
}

func (b *Bot) onStart(c telebot.Context) error {
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	rep, err := b.core.Start(ctx, userOf(c))
	if err != nil {
		return err
	}
	return b.deliver(c, rep)
}

func (b *Bot) onCallback(c telebot.Context) error {
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	rep, err := b.core.Callback(ctx, userOf(c), c.Callback().Data)
	if err != nil {
		return err
	}
	return b.deliver(c, rep)
}

func (b *Bot) deliver(c telebot.Context, rep Reply) error {
	if c.Callback() != nil {
		_ = c.Respond(&telebot.CallbackResponse{Text: rep.Notice}) // always: stops the button spinner
	}
	r := rep.Rendered
	if r.Text == "" {
		return nil
	}
	opts := []any{telebot.ModeHTML}
	text := r.Text
	if len(r.Keyboard) > 0 {
		opts = append(opts, markup(r.Keyboard))
		text = ui.PadWidth(text)
	}
	var err error
	if rep.Edit && c.Callback() != nil {
		err = c.Edit(text, opts...)
		if errors.Is(err, telebot.ErrSameMessageContent) {
			err = nil
		}
	} else {
		err = c.Send(text, opts...)
	}
	if err != nil {
		return err
	}
	if d := r.Document; d != nil {
		return c.Send(&telebot.Document{File: telebot.FromReader(bytes.NewReader(d.Data)), FileName: d.Name, MIME: "text/plain"})
	}
	return nil
}

func markup(keys [][]ui.Key) *telebot.ReplyMarkup {
	m := &telebot.ReplyMarkup{}
	for _, row := range keys {
		var r []telebot.InlineButton
		for _, k := range row {
			r = append(r, telebot.InlineButton{Text: k.Label, Data: k.Data, URL: k.URL})
		}
		m.InlineKeyboard = append(m.InlineKeyboard, r)
	}
	return m
}

// onLogin runs when a device login finishes: it sends a new message (the
// button message may be long gone).
func (b *Bot) onLogin(u User, res auth.LoginResult) {
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	rep, ok := b.core.LoginOutcome(ctx, u, res)
	if !ok || rep.Rendered.Text == "" {
		return
	}
	opts := []any{telebot.ModeHTML}
	text := rep.Rendered.Text
	if len(rep.Rendered.Keyboard) > 0 {
		opts = append(opts, markup(rep.Rendered.Keyboard))
		text = ui.PadWidth(text)
	}
	if _, err := b.tb.Send(telebot.ChatID(u.ID), text, opts...); err != nil {
		b.log.Error("send login result failed", "tg_id", u.ID, "error", redact(err.Error(), b.token))
	}
}

func (b *Bot) startLive(_ context.Context, tg int64, token, ns, pod, container string) error {
	rc, err := b.src.StreamLogs(context.Background(), token, ns, pod, container)
	if err != nil {
		return err
	}
	msg, err := b.tb.Send(telebot.ChatID(tg), "▶︎ <b>"+ui.Esc(pod)+"</b> / "+ui.Esc(container), telebot.ModeHTML)
	if err != nil {
		_ = rc.Close()
		return fmt.Errorf("live message: %s", redact(err.Error(), b.token))
	}
	if err := b.logs.Start(tg, rc, &liveEditor{tb: b.tb, msg: msg}); err != nil {
		_ = b.tb.Delete(msg)
		if errors.Is(err, logstream.ErrTooMany) {
			return ui.ErrLiveBusy
		}
		return err
	}
	return nil
}

// liveEditor shows a log stream by editing one message.
type liveEditor struct {
	tb   *telebot.Bot
	msg  *telebot.Message
	last string
}

func (e *liveEditor) Edit(_ context.Context, text string) error {
	_, err := e.tb.Edit(e.msg, text, telebot.ModeHTML)
	if err = mapEditErr(err); err == nil {
		e.last = text
	}
	return err
}

func (e *liveEditor) Done(_ context.Context, _ logstream.Reason) {
	text := "■"
	if e.last != "" {
		text = e.last + "\n■"
	}
	_, _ = e.tb.Edit(e.msg, text, telebot.ModeHTML)
}

// mapEditErr turns Telegram's answers into what logstream understands.
func mapEditErr(err error) error {
	if err == nil || errors.Is(err, telebot.ErrSameMessageContent) {
		return nil
	}
	var fe telebot.FloodError
	if errors.As(err, &fe) {
		return logstream.RetryAfter{D: time.Duration(fe.RetryAfter) * time.Second}
	}
	return err
}
