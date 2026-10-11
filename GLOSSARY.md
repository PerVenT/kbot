# GLOSSARY

Словник домену kbot (вимога конвенцій, розділ 1.2). Терміни тут мають збігатися
з термінами в коді, документації та конфігурації.

| Термін | Визначення |
|---|---|
| **kbot** | Telegram-бот для керування Kubernetes-кластером під ідентичністю користувача. |
| **Session** | Збережений у Redis, зашифрований (AES-256-GCM) набір OIDC-токенів і даних користувача, прив'язаний до Telegram ID. |
| **PendingLogin** | Незавершений логін device flow, що живе **в пам'яті** процесу до отримання токенів або TTL. |
| **Device flow** | OAuth 2.0 Device Authorization Grant (RFC 8628): бот отримує `user_code`, користувач підтверджує в браузері, бот опитує token-ендпоінт. |
| **user_code** | Короткий код, який бачить користувач і звіряє на сторінці OIDC-провайдера. |
| **device_code** | Секретний код, яким бот опитує token-ендпоінт; ніколи не показується й не логується. |
| **Allowlist** | Список дозволених Telegram ID (`ALLOWED_TELEGRAM_IDS`). |
| **Action** | Одиниця дозволу: `{Verb, Group, Resource, Subresource, Namespace, Name}`. |
| **SSAR** | `SelfSubjectAccessReview` — запит до apiserver «чи можу я виконати Action?» токеном користувача. |
| **Screen** | Опис екрана в UI-рушії: `ID()` + `Render()` → `View`. |
| **View** | Результат рендеру: текст (HTML), ряди кнопок, необов'язковий файл. |
| **Nav state** | Стан навігації екрана в Redis (`kbot:nav:<tg_id>:<viewKey>`), на який посилається короткий `callback_data`. |
| **Live-stream** | Обмежений у часі потік логів пода з періодичним редагуванням повідомлення (`internal/logstream`). |
| **Tail** | Останні N рядків логу контейнера. |
| **Provider** | OIDC-провайдер (напр. Authelia); у коді не хардкодиться, налаштовується через env. |
| **Cluster OIDC** | Налаштування kube-apiserver на довіру до OIDC-провайдера; визначає username/groups для RBAC. |
| **PoLP** | Principle of Least Privilege: кожен суб'єкт має мінімум прав. |
| **ZTA** | Zero Trust Architecture: не довіряємо автоматично жодному суб'єкту. |
| **GitOps** | Декларативна доставка: Git — джерело правди, ArgoCD синхронізує стан. |
| **Stand** | Локальний тестовий стенд (Vagrant+Hyper-V, kind, OIDC, Redis, ArgoCD). |
| **`*_FILE`** | Патерн секретів: значення з файла має вищий пріоритет за змінну середовища. |
