---
name: mygo-maintenance
description: Maintain Go applications using github.com/egoist/mygo, including UI changes, crash fixes, and dependency upgrades. Apply MyGo-specific lifetime, identity, threading, and testing practices.
---

# MyGo app maintenance

Check the app's pinned MyGo version and existing conventions before changing APIs. Locate its source with `go list -m -f '{{.Dir}}' github.com/egoist/mygo`; read `ui/doc.go` and relevant implementation comments. Read `docs/ui/migration.md` only for major-version upgrades, including minor-version bumps while on `0.x` (for example, `0.2.x` to `0.3.x`, or `1.x` to `2.x`). Confirm API availability against the pinned source.

The native UI rules below apply where the app uses package `ui`; preserve a web app's frontend and typed Go/TypeScript bindings.

## UI lifetime and identity

- MyGo 1.0 views are `func()` and run once per mount. Obtain window services with `ui.Current()` while constructing a view or running its handlers. Capture the Context before starting a worker and publish through `Context.Post` or `Window.Update`.
- Elements remain valid while mounted. Store references for focus and geometry only with cleanup on unmount; keep widget state separate per window. Use `Element.Focus()` from handlers and `AutoFocus()` for initial focus.
- Use stable `.Key(key)` / keyed `ui.For` identity for collections. `ui.Dynamic` replaces its subtree whenever its dependencies change; keep terminals, editors and inputs outside broad revision-driven rebuilds.
- Read committed `Element.Bounds()` in input handlers or after layout. Follow size through `Element.Size()` in reactive bindings.

## Input and actions

- Inputs bind signals, with changes handled by `OnChange` / `OnSubmit`. Plain field mutations require synchronizing the corresponding app signals; `Frame()` and `Invalidate()` do not rebuild a retained view.
- Use `Element.OnShortcut` for scoped commands and `ui.Shortcut` for window commands. Review terminal `OnKey` consumption before relying on window shortcuts.
- Styles use package `style`. State attributes (`Hover`, `Pressed`, `Focused`, `Disabled`, `Checked`, `Enter`, `Exit`) take constants only; use reactive `style.Dynamic` outside them when appearance depends on app state.

## State, work, and rendering

- Bind changing properties to signals and use `ui.Show`, `ui.For` or narrowly keyed `ui.DynamicOn` for structure. Effects must read the signals that should trigger them, including before early returns on plain fields.
- Keep slow I/O and expensive computation off the UI thread. Publish results through `Window.Update`; it is asynchronous. `Invalidate` requests redraws without synchronizing model writes. Cancel obsolete jobs or reject stale results after source changes or window closure.
- Keep drawing callbacks limited to painting; they can run repeatedly. Prefer MyGo widgets/base widgets to preserve keyboard, focus, disabled, and accessibility behavior. Follow the app's theme and sizing conventions.

## Verification

- Reproduce UI failures with `ui.NewTester`. Exercise extra frames while elements disappear and return, plus relevant focus, typing, and shortcut behavior.
- Run targeted regression tests, `go tool mygo vet .`, and `CGO_ENABLED=0 go test ./...`. Tests must drive actual interactions or synchronize app signals after direct model changes. Observe toasts and effects through Tester APIs rather than expecting the view body to run every frame. Use race checks when changing shared state, and inspect rendered output or the native app when changing layout/platform behavior.
- For upgrades, preview with `go tool mygo migrate-ui .`, apply with `-write`, and review persistent identity/services, separately assigned keys and derived bound values manually. Verify affected API/lifecycle assumptions against the new pinned source and rerun relevant UI tests. Report remaining platform-specific verification limits.
