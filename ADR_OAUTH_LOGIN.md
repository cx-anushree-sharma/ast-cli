# ADR: Browser-Based OAuth Login for ast-cli

**Status:** ""
**Date:** 2026-05-22
**Feature:** `cx auth login` subcommand
**Related files:** [internal/wrappers/oauth_pkce.go](internal/wrappers/oauth_pkce.go), [internal/commands/auth_login.go](internal/commands/auth_login.go), [AUTH_LOGIN_GUIDE.md](AUTH_LOGIN_GUIDE.md)

## Context

The ast-cli previously supported three non-interactive authentication mechanisms: API key paste (`--apikey` / `cx configure`), client credentials grant (`--client-id` + `--client-secret`), and username/password (used internally by `cx auth register`). None of these provided the modern, browser-based "sign in like the website" UX that users expect from tools like `gh auth login`, `gcloud auth login`, and `aws sso login`.

This ADR records the design decisions made while adding the new `cx auth login` subcommand that closes this gap.

---

## Decisions

### 1. Use OAuth 2.0 Authorization Code flow with PKCE (S256)

**Chosen:** Authorization Code flow with PKCE (RFC 7636), using `code_challenge_method=S256`.

**Rejected alternatives:**
- **Device Authorization Grant (RFC 8628):** Cleaner for headless boxes, but would require Keycloak to enable the device endpoint on the `ide-integration` client. Current `ide-integration` configuration doesn't include device flow.
- **Implicit flow:** Deprecated by OAuth 2.1 due to known security issues with token leakage via URL fragments.
- **Password grant (ROPC):** Requires the CLI to handle credentials directly, defeating the whole point of browser-based login.

**Why:** Auth Code + PKCE is the OAuth 2.0 standard for public clients (no client secret). Same flow used by every modern CLI for the same use case. PKCE provides protection against authorization code interception, making it safe to ship in a distributed binary with no client secret.

---

### 2. Use a localhost HTTP listener for the callback (not manual copy-paste)

**Chosen:** The CLI starts a temporary HTTP listener on a free local port; Keycloak redirects the browser to that listener.

**Rejected alternatives:**
- **Manual copy-paste fallback (à la `gcloud --no-launch-browser`):** Defers UX cost to the user; valuable only when localhost isn't available. Documented as a follow-up; not in this PR's scope. The `--no-browser` flag covers the related case of "print the URL, but still use the localhost listener."
- **Custom URL scheme (e.g., `cx://callback`):** Requires registering the scheme with the OS; cross-platform complexity; not standard for CLI tools.

**Why:** Localhost listener is the de-facto standard for CLI OAuth callbacks (used by `gh`, `gcloud`, `aws sso`, `az login`). Once Keycloak has it whitelisted, it's the simplest and most reliable UX.

---

### 3. Default `--client-id` to `ide-integration`

**Chosen:** The default Keycloak client_id is `ide-integration` — the same client used by the official Checkmarx One VS Code extension.

**Rejected alternatives:**
- **`ast-app`:** The legacy client used for web-app SSO and API key/refresh-token flows. Its `redirectUris` whitelist contains only `https://*.ast.checkmarx.net/*` patterns — no `localhost`. Empirically rejects our flow with `Invalid parameter: redirect_uri`.
- **New dedicated `ast-cli` client:** Cleanest long-term option, but requires coordinating an IAM-team change across every regional Keycloak realm (`eu`, `de`, `iam.checkmarx.net`, `ind-2`, etc.). Out of scope for this PR.

**Why:** `ide-integration` is a public client with Standard Flow enabled, `http://localhost:*` whitelisted, PKCE supported, and the `ast-api`/`iam-api` scopes available as default client scopes. It already ships in production for the VS Code extension. Reusing it unblocks our feature today with zero IAM-side dependency. A future PR can switch to a dedicated `ast-cli` client once IAM provisions one.

---

### 4. Bind listener to `127.0.0.1`, advertise redirect URI as `localhost`, callback path `/checkmarx1/callback`

**Chosen:**
- TCP listener binds to `127.0.0.1:<port>` (loopback-only).
- The `redirect_uri` sent to Keycloak uses the hostname `localhost`, not `127.0.0.1`.
- The path is `/checkmarx1/callback`, not a generic `/callback`.

**Rejected alternatives:**
- **Advertise `127.0.0.1` (matching the listener):** Cleaner semantically, but Keycloak does **literal string matching** on the redirect URI whitelist. The `ide-integration` whitelist uses `localhost`, not `127.0.0.1`. The two are distinct strings to Keycloak, even though they resolve to the same address.
- **Bind to `0.0.0.0`:** Accepts connections from non-loopback addresses; security risk.
- **Use a generic path like `/callback`:** Would also work *if* the whitelist were `http://localhost:*/*`, but the existing whitelist specifically uses `http://localhost:*/checkmarx1/callback`.

**Why:** This combination matches what the VS Code extension uses and what Keycloak's `ide-integration` client expects. The listener stays on `127.0.0.1` so it's loopback-only and secure; the browser resolves `localhost → 127.0.0.1` locally before connecting, so the actual network behavior is unchanged.

---

### 5. Request scope `openid offline_access`

**Chosen:** The authorize URL requests `scope=openid offline_access`.

**Rejected alternatives:**
- **Explicit scope list `openid offline_access ast-api iam-api`:** Initially attempted, would request the Checkmarx API scopes explicitly.

**Why:** The VS Code extension demonstrated that `openid offline_access` is sufficient — the API scopes (`ast-api`, `iam-api`) are configured as **default client scopes** on `ide-integration` in Keycloak, so they're granted automatically without being requested. Decoded JWTs from successful logins confirm this. Requesting them explicitly is redundant; not requesting them keeps our authorize URL aligned with the working VS Code reference implementation.

---

### 6. Accept session-bound `Refresh` tokens (don't force `Offline`)

**Chosen:** The CLI does not pass `prompt=consent` in its authorize URL. Keycloak issues session-bound `Refresh` tokens (~9-12 hour lifetime) under SSO, not `Offline` tokens.

**Rejected alternatives:**
- **Adding `prompt=consent` to force Offline tokens:** Would issue long-lived offline tokens, but requires showing the consent screen on every login — interrupts the silent SSO experience users get from this flow.

**Why:** Session-bound tokens are the right model for *interactive* OAuth login. They're more secure (smaller blast radius if leaked), match the behavior of `gh auth login`, `gcloud auth login`, etc., and trade off correctly for users who renew via `cx auth login` rather than persisting credentials indefinitely. Users who need long-lived offline tokens for unattended scripts already have the explicit path: `cx configure` with an API key generated from the Checkmarx One web UI. Documented in [AUTH_LOGIN_GUIDE.md § Token Lifecycle](AUTH_LOGIN_GUIDE.md).

---

### 7. Reuse existing IAM URL resolution via new `GetRealmURL()` helper

**Chosen:** Extract a new `GetRealmURL()` function from the existing [`GetAuthURI()` in client.go:881](internal/wrappers/client.go#L881). `GetAuthURI()` becomes a thin wrapper that calls `GetRealmURL()` and appends the `protocol/openid-connect/token` suffix.

**Rejected alternatives:**
- **Hardcode the IAM URL in our OAuth code:** Would break for users on regional IAMs (`eu.iam`, `de.iam`, `ind-2.iam`). The existing resolution chain handles regional detection via JWT claims, env vars, config file, and flags — reproducing that logic in our code would duplicate ~50 lines and create two sources of truth.
- **Construct the URL inline in `runAuthLogin`:** Same problem — re-implementing tenant/region resolution.

**Why:** `GetAuthURI()` already correctly resolves the IAM realm URL across all input sources (JWT claims, env vars, `--base-auth-uri`, `--base-uri` → `addTenantAuthURI`). Extracting the realm-root half lets us reuse all of that logic and only adds two new lines to the wrapper. Existing callers of `GetAuthURI()` see no behavior change (compile and runtime checked).

---

### 8. Persist the refresh token under existing `cx_apikey` config key + print `CX_APIKEY=...` to stdout

**Chosen:**
- After successful login, save the refresh token to `~/.checkmarx/checkmarxcli.yaml` under the `cx_apikey` key (`params.AstAPIKey`), using the existing `configuration.SafeWriteSingleConfigKeyString`.
- Also print `CX_APIKEY=<refresh_token>` to stdout, matching the existing `cx auth register` convention.

**Rejected alternatives:**
- **OS keychain integration (Windows Credential Manager / macOS Keychain / freedesktop.org Secret Service):** More secure, but adds significant cross-platform complexity and changes the surface for existing CLI commands that read from the config file. Out of scope.
- **A new config key separate from `cx_apikey`:** Would require every command to know about both keys. Defeats the goal of transparent integration.
- **File only, no stdout print:** Breaks parity with `cx auth register`, which emits `CX_CLIENT_ID=` / `CX_CLIENT_SECRET=` for scripting. Some users pipe `cx auth login` into `tee` or shell substitution.

**Why:** Saving to the existing `cx_apikey` key means every existing command (`scan list`, `project create`, etc.) authenticates transparently using the saved token — no other code needs to change. The refresh-token grant in [client.go:742-752](internal/wrappers/client.go#L742-L752) picks it up automatically. Printing to stdout maintains parity with `auth register` and supports scripting. Documented warnings about the leak risk go in the user guide.

---

### 9. Set `ApikeyOverrideFlag = true` inside `runAuthLogin` so explicit flags win over JWT-extracted URLs

**Chosen:** As the first action in `runAuthLogin()`, call `viper.Set(params.ApikeyOverrideFlag, true)` before calling `GetRealmURL()`.

**Rejected alternatives:**
- **Leave the default behavior:** `GetRealmURL()` would extract the realm URL from the existing API key's JWT (if any), silently ignoring `--tenant` and `--base-auth-uri` flags. Edge-case testing surfaced this as a real bug — `cx auth login --tenant nonexistent` was completing successfully against the wrong tenant.
- **Construct the realm URL manually inside `runAuthLogin`:** Bypasses the existing resolution logic and duplicates it.

**Why:** For an explicit login command, the user's flag values are authoritative. The user might be logging into a different tenant than the one their (existing, now-stale) credential is for. This was caught and fixed during edge-case testing — the bad-tenant test originally "succeeded" silently, masking the issue. The fix is a single line.

---

### 10. Provide `--no-browser` flag for headless and firewalled environments

**Chosen:** Add a `--no-browser` boolean flag. When set, the CLI prints the authorize URL to stdout and skips the auto-launch attempt. The user copies the URL into a browser on any device that has access to the IAM and their account.

**Rejected alternatives:**
- **No fallback (always auto-launch):** Breaks for SSH sessions, headless servers, CI runners, and environments where the default browser isn't usable.
- **Full manual-paste flow (user pastes the post-login URL back into the CLI):** Larger code change; could ship later if there's demand.

**Why:** `--no-browser` handles the common headless case (SSH, remote server, restrictive corporate desktop) at low implementation cost (~5 lines). The local HTTP listener still starts and receives the redirect normally — only the browser-launch step is suppressed. Matches `gcloud auth login --no-launch-browser` and `gh auth login --web` conventions.

---

## Consequences

**Positive:**
- The feature ships against existing IAM infrastructure with zero new Keycloak configuration required.
- Tokens are interchangeable with existing API keys — no other command needs to change.
- Implementation is ~250 LOC of production code + 200 LOC of tests; small enough to maintain and audit.
- The user experience matches industry-standard CLI auth (`gh`, `gcloud`, `aws sso`).

**Negative / open follow-ups:**
- Reusing `ide-integration` is pragmatic but means the CLI appears as "the IDE plugin" in IAM audit logs. A future migration to a dedicated `ast-cli` Keycloak client would be cleaner.
- Tokens issued by `cx auth login` are session-bound (~9-12h), not offline. Users transitioning from long-lived web-UI-generated API keys may be surprised; documented as a tradeoff in the user guide.
- No `cx auth logout` command yet; logging out requires either clearing the config file manually or signing out from the web UI to invalidate the SSO session.
- Manual copy-paste fallback (`gcloud`-style) not implemented; deferred to a follow-up if there's demand for environments where neither auto-browser nor URL-copy works.

## Summary — the 10 decisions at a glance

| # | Decision | One-line rationale |
|---|---|---|
| 1 | OAuth 2.0 Auth Code + PKCE S256 | Industry standard for public CLI clients |
| 2 | Localhost HTTP listener for callback | Matches `gh`, `gcloud`, `aws sso` pattern |
| 3 | Default `client_id` = `ide-integration` | Reuses VS Code plugin's already-configured Keycloak client |
| 4 | Bind 127.0.0.1; advertise `localhost`; path `/checkmarx1/callback` | Matches the Keycloak whitelist exactly |
| 5 | Request scope `openid offline_access` | API scopes come along as default client scopes |
| 6 | Accept session-bound `Refresh` tokens | Better security + matches industry CLIs |
| 7 | Reuse `GetAuthURI()` via new `GetRealmURL()` helper | Single source of truth for URL resolution |
| 8 | Save token under existing `cx_apikey` config key | Every existing command works transparently |
| 9 | Set `ApikeyOverrideFlag=true` in `runAuthLogin` | Bug fix: explicit flags beat JWT-inherited URLs |
| 10 | `--no-browser` flag for headless support | ~5 LOC covers SSH/CI/restrictive-firewall cases |

## References

- [RFC 7636: PKCE](https://datatracker.ietf.org/doc/html/rfc7636)
- [RFC 8252: OAuth 2.0 for Native Apps](https://datatracker.ietf.org/doc/html/rfc8252)
- [AUTH_LOGIN_GUIDE.md](AUTH_LOGIN_GUIDE.md) — end-user documentation
- [Checkmarx/ast-vscode-extension](https://github.com/Checkmarx/ast-vscode-extension) — reference implementation for the `ide-integration` client