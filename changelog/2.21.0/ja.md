## 新機能

- Citeck モバイルアプリ（`mobile_app_client`）および Citeck Claude Tools MCP（`citeck-ai-agent`）向けの Keycloak 認証に対応しました。両方の PKCE パブリック OIDC クライアントとプロキシ用オーディエンスマッパーを `ecos-app` レルムに含め、既存環境でも Keycloak 起動時にカスタム設定を上書きせず自動追加します。
- `/eis.json` とプロキシ経由での Keycloak OpenID Connect 公開ディスカバリに対応しました。外部クライアントにはコンテナ内部アドレスではなく環境の公開ホスト・スキーム・ポートが返され、リバースプロキシ配下やカスタムポート環境でも正しく動作します。

## 修正

- 外部 SMTP が未設定の場合、`notifications` が起動時に `mailpit` を待機するようにしました。
