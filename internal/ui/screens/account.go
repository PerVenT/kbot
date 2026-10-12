package screens

import (
	"context"
	"strings"

	"kbot/internal/i18n"
	"kbot/internal/k8s"
	"kbot/internal/ui"
)

func init() {
	add("login", loginScreen)
	add("login.begin", loginBegin)
	add("login.cancel", loginCancel)
	add("home", home)
	add("settings", settings)
	add("lang", langScreen)
	add("lang.set", langSet)
	add("logout.confirm", logoutConfirm)
	add("logout.do", logoutDo)
}

func loginScreen(_ context.Context, env *ui.Env, _ ui.Params) (ui.View, error) {
	return ui.View{Text: env.T("login.text"), Rows: [][]ui.Button{{btn(env.T("login.btn"), "login.begin")}}}, nil
}

func loginBegin(ctx context.Context, env *ui.Env, _ ui.Params) (ui.View, error) {
	da, err := env.Login.Begin(ctx)
	if err != nil {
		return ui.View{Text: env.T("login.failed"), Rows: [][]ui.Button{{btn(env.T("login.btn"), "login")}}}, nil
	}
	link := da.VerificationURIComplete
	if link == "" {
		link = da.VerificationURI
	}
	return ui.View{
		Text: env.T("login.begin", ui.Esc(da.UserCode)),
		Rows: [][]ui.Button{
			{{Label: env.T("login.open"), URL: link}},
			{btn(env.T("login.cancel"), "login.cancel")},
		},
	}, nil
}

func loginCancel(_ context.Context, env *ui.Env, _ ui.Params) (ui.View, error) {
	env.Login.Cancel()
	return loginScreen(context.Background(), env, nil)
}

func home(ctx context.Context, env *ui.Env, _ ui.Params) (ui.View, error) {
	var rows [][]ui.Button
	if env.Authz.Can(ctx, k8s.Action{Verb: "list", Resource: "nodes"}) {
		rows = append(rows, []ui.Button{btn(env.T("home.nodes"), "nodes")})
	}
	rows = append(rows,
		[]ui.Button{btn(env.T("home.namespaces"), "namespaces")},
		[]ui.Button{btn(env.T("home.settings"), "settings")},
	)
	return ui.View{
		Text: env.T("home.title", ui.Esc(env.Username), ui.Esc(strings.Join(env.Groups, ", "))),
		Rows: rows,
	}, nil
}

func settings(_ context.Context, env *ui.Env, _ ui.Params) (ui.View, error) {
	return ui.View{
		Text: env.T("settings.title"),
		Rows: [][]ui.Button{
			{btn(env.T("settings.lang"), "lang")},
			{btn(env.T("settings.logout"), "logout.confirm")},
			ui.HomeRow(env),
		},
	}, nil
}

func langScreen(_ context.Context, env *ui.Env, _ ui.Params) (ui.View, error) {
	return ui.View{
		Text: env.T("lang.title"),
		Rows: [][]ui.Button{
			{btn(i18n.T(i18n.UK, "lang.name"), "lang.set", "lang", "uk"), btn(i18n.T(i18n.EN, "lang.name"), "lang.set", "lang", "en")},
			ui.BackRow(env, ui.Target{Screen: "settings"}),
		},
	}, nil
}

func langSet(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	if l, ok := i18n.Parse(p.Get("lang")); ok {
		if err := env.Account.SetLang(ctx, l); err != nil {
			return ui.View{}, err
		}
		env.Lang = l
	}
	return settings(ctx, env, nil)
}

func logoutConfirm(_ context.Context, env *ui.Env, _ ui.Params) (ui.View, error) {
	return ui.ConfirmView(env, env.T("logout.confirm"), ui.Target{Screen: "logout.do"}, ui.Target{Screen: "settings"}), nil
}

func logoutDo(ctx context.Context, env *ui.Env, _ ui.Params) (ui.View, error) {
	if err := env.Account.Logout(ctx); err != nil {
		return ui.View{}, err
	}
	v, _ := loginScreen(ctx, env, nil)
	v.Text = env.T("logout.done") + "\n\n" + v.Text
	return v, nil
}
