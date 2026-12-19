# QQ bridge structure

- `api.go` implements the official QQ HTTP API; `gateway.go` owns WebSocket lifecycle.
- `bridge.go` owns private-chat authorization, bindings, command routing and pending replies.
- Use existing dependencies and the guarded daemon RPC for all terminal access.
- Keep credentials, pairing codes and message bodies out of logs and ordinary persisted files. The desktop channel may store credentials only in MyGo's system credential store; metadata contains a credential reference, never the secret.
- `qr.go` follows the official `@tencent-connect/qqbot-connector` protocol; `channel.go` owns the application's connection lifecycle and UI controls.
- Tests use local HTTP/WebSocket servers and fake RPCs; real QQ acceptance is recorded separately.
