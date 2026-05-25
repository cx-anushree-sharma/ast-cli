# Browser-Based OAuth Login Guide

This guide explains how to use the `cx auth login` command — an interactive, browser-based OAuth login for the Checkmarx One CLI, matching the user experience of `gh auth login`, `gcloud auth login`, and `aws sso login`.

## Overview

The AST CLI supports three authentication methods, each suited to a different use case:

| Method | Command | Token type | Lifetime | Best for |
|---|---|---|---|---|
| **OAuth browser login** (this guide) | `cx auth login` | Session-bound refresh token | ~9-12 hours | Day-to-day interactive use |
| **API key** | `cx configure` + paste key | Long-lived offline token | Days/weeks/months | Long-running scripts, unattended servers |
| **Client credentials** | `cx auth register` to create; pass via `--client-id`/`--client-secret` | Bearer token | Until rotated | CI/CD pipelines |

All three methods produce credentials that the CLI uses transparently for every subsequent command. After authenticating once, you can run any `cx` command without passing credentials again.

---

## Prerequisites

You need the `cx` binary on your PATH. Two contexts:

| Context | How to get it |
|---|---|
| **Released version (recommended)** | Download from [github.com/Checkmarx/ast-cli/releases](https://github.com/Checkmarx/ast-cli/releases), extract, add to system PATH. Then `cx` works in any terminal. |
| **Local dev build** | Run `go build -o bin/cx.exe ./cmd` from the repo root, then either prefix every command with `.\bin\` or add the bin folder to PATH: `$env:Path = "$PWD\bin;" + $env:Path` (PowerShell) |

This guide assumes you can run `cx ...` directly. Substitute `.\bin\cx.exe` if you're on a dev build without the PATH update.

---

## Quick Start

```powershell
cx auth login --tenant <your-tenant> --base-auth-uri https://<region>.iam.checkmarx.net
```

Concrete example for the EU region:

```powershell
cx auth login --tenant my-tenant --base-auth-uri https://eu.iam.checkmarx.net
```

What happens:

1. Your default browser opens to the Checkmarx One IAM login page.
2. You sign in (with MFA if your account requires it).
3. The browser shows: *"Authentication successful. You can close this tab."*
4. The terminal prints `Authenticated. Token saved to ...`
5. Every subsequent `cx ...` command authenticates automatically.

Verify it worked:

```powershell
cx auth validate
```

Expected output: `Successfully authenticated to Checkmarx One server!`

---

## Available Flags

| Flag | Default | Description |
|---|---|---|
| `--tenant <slug>` | (from config) | Your Checkmarx One tenant slug. Required for first-time login. |
| `--base-auth-uri <url>` | (from config) | The IAM URL for your region. Example: `https://eu.iam.checkmarx.net` |
| `--client-id <id>` | `ide-integration` | OAuth client to authenticate against. Override only if instructed by your IAM admin. |
| `--port <number>` | `0` (auto-pick) | Local port for the OAuth callback listener. Use a specific port if your firewall requires it. |
| `--no-browser` | `false` | Print the authorization URL to the terminal instead of auto-launching a browser. Useful for SSH sessions or headless machines. |
| `--debug` | `false` | Show detailed logs of the login process (URL resolution, HTTP calls, etc.). |

### Headless / SSH example

```powershell
cx auth login --no-browser --tenant my-tenant --base-auth-uri https://eu.iam.checkmarx.net
```

The terminal prints the authorization URL. Copy it, open in any browser on your local machine, complete the login. The CLI's local listener still completes the flow (the browser's redirect hits your `localhost` port).

---

## Token Lifecycle

This section explains what the saved token actually is and how long it lasts. Understanding this prevents confusion when commands suddenly stop working after a few hours.

### Three kinds of tokens

OAuth issues three different token types, with very different roles:

| Token type | Role | Lifetime | Where it lives |
|---|---|---|---|
| **Access token** | The actual credential sent on each API call (`Authorization: Bearer <token>`). | Short (~5 min default) | In CLI memory only, regenerated for every command |
| **Refresh token** (`typ: Refresh`) | Used to silently obtain new access tokens. Tied to your IAM SSO session. | Session-bound (~9-12 hours) | Saved to your config file |
| **Offline token** (`typ: Offline`) | Same role as a refresh token, but survives SSO session expiry. Acts like a long-lived API key. | Days, weeks, or months | Saved to your config file |

### Which type does `cx auth login` produce?

A **session-bound refresh token** (`typ: Refresh`). It lives roughly **9-12 hours** — exactly as long as your Keycloak SSO session.

The access token you actually call APIs with is regenerated transparently for every command. You never see it.

You can verify the token type yourself by decoding it:

```powershell
$line = Select-String -Path "$env:USERPROFILE\.checkmarx\checkmarxcli.yaml" -Pattern '^\s*cx_apikey\s*:' | Select-Object -First 1
$apikey = ($line.Line -split ':',2)[1].Trim().Trim('"').Trim("'")
$payload = $apikey.Split('.')[1]
while ($payload.Length % 4 -ne 0) { $payload += '=' }
[System.Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($payload.Replace('-','+').Replace('_','/'))) | ConvertFrom-Json | Select-Object azp, typ, scope, iat, exp
```

This prints the token's claims without exposing the token value itself. Look for `typ: Refresh` (OAuth login) vs `typ: Offline` (web-UI-generated API key).

### What happens when the token expires

| Moment | What you see |
|---|---|
| 0 to ~9 hours after login | Every `cx` command works silently |
| ~9-12 hours later | Your Keycloak SSO session expires |
| Next command after expiry | Error: `Provided credentials are invalid` or `Token is not active` |
| You re-run `cx auth login` | Browser opens. If your browser still has an active IAM session cookie, login completes silently (no credential re-prompt) in ~2 seconds. Token refreshed. |
| The next day, after browser cookie also expired | `cx auth login` opens the browser, you sign in fully (credentials + MFA). Roughly one full re-auth per day. |

### Why not long-lived offline tokens?

We deliberately issue session-bound refresh tokens, not long-lived offline tokens. The trade-offs:

| Aspect | Session-bound refresh (our choice) | Offline token |
|---|---|---|
| Lifetime | ~9-12 hours | Days/weeks/months |
| Security blast radius if leaked | Lower | Higher |
| Requires periodic re-login | Yes (~once a day) | No |
| Matches industry CLIs (`gh`, `gcloud`, `aws sso`) | Yes | No |
| Suitable for unattended scripts | No | Yes |

For unattended scripts or long-running services, use the API-key method instead (see below).

---

## Alternative: API Key Authentication

For workflows where periodic re-login isn't practical (CI scripts running for days, cron jobs, server-side automation), use a long-lived API key generated from the Checkmarx One web UI.

### Setup

1. In the Checkmarx One web app, navigate to **Settings → API Keys → Generate**.
2. Copy the generated API key (it's a long-lived offline token).
3. Configure the CLI to use it:

```powershell
cx configure
```

You'll be prompted interactively for:
- `AST Base URI` (e.g., `https://eu.ast.checkmarx.net/`)
- `AST Base Auth URI (IAM)` (e.g., `https://eu.iam.checkmarx.net/`)
- `AST Tenant` (your tenant slug)
- Choice of API Key vs Client ID/Secret — choose API Key
- The API Key value (paste from step 2)

Or pass everything inline:

```powershell
cx --apikey <your-api-key> --tenant <your-tenant> --base-auth-uri https://eu.iam.checkmarx.net --base-uri https://eu.ast.checkmarx.net auth validate
```

### Verify

```powershell
cx auth validate
```

After this, every command uses the API key. It will work for months — until you rotate it or revoke it from the web UI.

---

## Alternative: Client Credentials (for CI/CD)

For CI/CD pipelines (GitHub Actions, Jenkins, Azure DevOps, GitLab CI), use service-account-style client credentials. These don't require a browser or human interaction.

### Setup

Generate a client_id and client_secret pair using `cx auth register`:

```powershell
cx auth register -u <your-username> -p <your-password> -r ast-admin --base-auth-uri https://eu.iam.checkmarx.net --tenant <your-tenant>
```

This prints:
```
CX_CLIENT_ID=ast-plugins-<uuid>
CX_CLIENT_SECRET=<secret>
```

Store these as secrets in your CI environment. Then in your pipeline:

```powershell
cx --client-id $env:CX_CLIENT_ID --client-secret $env:CX_CLIENT_SECRET --base-uri https://eu.ast.checkmarx.net --base-auth-uri https://eu.iam.checkmarx.net --tenant <your-tenant> <any-command>
```

Or set environment variables once at the start of the pipeline:

```powershell
$env:CX_CLIENT_ID = "ast-plugins-..."
$env:CX_CLIENT_SECRET = "..."
$env:CX_BASE_URI = "https://eu.ast.checkmarx.net"
$env:CX_BASE_AUTH_URI = "https://eu.iam.checkmarx.net"
$env:CX_TENANT = "<your-tenant>"

cx <any-command>
```

---

## Common Workflows

These work with any of the three auth methods after initial setup.

### Create a project

```powershell
cx project create --project-name MyProject
```

Optional flags:
- `--groups <group1,group2>` — assign to groups
- `--tags "tag1:value1,tag2:value2"` — add tags
- `--application-id <id>` — link to an application

Output: prints the new project's ID. Save it for the next step.

### Run a scan

```powershell
cx scan create --project-name MyProject -s C:\path\to\code --branch main
```

Common parameters:
- `--project-name <name>` — the project to scan against (required)
- `-s <path>` or `--source-path <path>` — source code location (folder or git URL)
- `--branch <name>` — branch label for the scan
- `--scan-types sast,sca,iac-security,api-security,secret-detection,containers,scs` — which engines to run
- `--async` — return immediately without waiting for the scan to complete

Example: SAST-only scan, fire-and-forget:

```powershell
cx scan create --project-name MyProject -s . --branch main --scan-types sast --async
```

By default the command blocks until the scan finishes. Use `--async` for CI/CD.

### List scans

```powershell
cx scan list --filter "limit=10"
```

Filter examples:

```powershell
cx scan list --filter "limit=5,statuses=Completed"
cx scan list --filter "project-id=<project-id>"
cx scan list --filter "limit=10,statuses=Completed,Failed"
```

### Check scan status

```powershell
cx scan show --scan-id <scan-id>
```

### View scan results

```powershell
cx results show --scan-id <scan-id>
```

Useful options:
- `--report-format json` — JSON output for scripting
- `--report-format sarif` — SARIF format (for GitHub code scanning, etc.)
- `--report-format pdf --output-name MyReport` — PDF report
- `--output-path <dir>` — where to save the report file
- `--filter "severity=high;critical"` — filter by severity

Example — JSON report of high+critical findings:

```powershell
cx results show --scan-id <scan-id> --report-format json --filter "severity=high;critical" --output-name results --output-path .
# Produces .\results.json
```

### List projects

```powershell
cx project list --filter "limit=10"
```

### Show / delete a project

```powershell
cx project show --project-id <project-id>
cx project delete --project-id <project-id>
```

### See current effective configuration

```powershell
cx configure show
```

Prints the active config (URIs, tenant, masked API key). Useful for confirming which auth method is active.

---

## Capability Reference

All commands work with all three auth methods. The only practical difference is **how long the credential lasts**.

| Command | OAuth login | API key | Client credentials |
|---|---|---|---|
| `cx auth validate` | Yes | Yes | Yes |
| `cx scan list` | Yes | Yes | Yes |
| `cx scan show` | Yes | Yes | Yes |
| `cx scan create` | Yes | Yes | Yes |
| `cx scan cancel` | Yes | Yes | Yes |
| `cx project list` | Yes | Yes | Yes |
| `cx project show` | Yes | Yes | Yes |
| `cx project create` | Yes | Yes | Yes |
| `cx project delete` | Yes | Yes | Yes |
| `cx results show` | Yes | Yes | Yes |
| Credential lifetime | ~9-12 hours | Months | Until rotated |

---

## Troubleshooting

### `Invalid parameter: redirect_uri` (in the browser, during login)

Cause: the `--client-id` you're using doesn't have `http://localhost:*` whitelisted on its Keycloak client.

Fix: use the default `--client-id ide-integration`. Only override `--client-id` if your IAM admin has set up a different client and instructed you to use it.

### `realm not found at https://...`

Cause: `--tenant` value doesn't match a real Keycloak realm.

Fix: confirm your tenant slug. You can check via `cx configure show`, or check the URL when you log into the Checkmarx One web app (`https://eu.ast.checkmarx.net/<your-tenant>/...`).

### `Provided credentials are invalid` or `Token is not active`

Cause: your OAuth-login token has expired (it's session-bound, ~9-12 hour lifetime).

Fix: run `cx auth login` again. If your browser still has an active IAM session cookie, the re-login completes silently in ~2 seconds without prompting for credentials.

### Browser doesn't auto-open

Cause: rare — depends on OS and default-browser configuration.

Fix: use `cx auth login --no-browser` and copy the printed URL into a browser manually. The local listener still completes the flow normally.

### Login hangs at "Waiting for authentication..."

Cause: the browser flow didn't complete (you closed the tab, hit an error page, took too long).

Fix:
- Hit `Ctrl+C` to abort the CLI.
- Re-run the login.
- If you see a Keycloak error page in the browser before the redirect, capture the URL and error text — that tells you what's misconfigured.

The CLI has a 5-minute timeout, so it won't hang forever in any case.

### "Couldn't start local callback listener" / port-binding error

Cause: another process is using your chosen port, or your machine's firewall is blocking the localhost listener.

Fix:
- Don't pass `--port` (or use `--port 0`) to let the OS pick a free port.
- If a firewall is blocking loopback connections (rare), check Windows Defender Firewall or your corporate security software.

---

## Best Practices

- **For daily use:** `cx auth login` once a day. SSO makes re-auth nearly instantaneous after the first credential prompt.
- **For CI/CD:** Always use client credentials (`--client-id` / `--client-secret`), stored as secrets in your CI provider. Don't bake API keys into pipeline definitions.
- **For server scripts:** Generate an API key from the web UI, store it in a secrets manager, and reference it via `--apikey` or `CX_APIKEY` env var. Avoid scripts that try to do interactive `cx auth login`.
- **Treat your saved token as a credential.** It lives at `~/.checkmarx/checkmarxcli.yaml`. Don't commit this file to version control, don't paste tokens into chat/email, don't share screenshots of `cx auth login` output that include the `CX_APIKEY=...` line.
- **Rotate API keys periodically.** From the web UI, you can revoke and regenerate keys. Update `cx configure` afterward.

---

## How `cx auth login` Works Under the Hood

For developers and security reviewers interested in the technical details.

The command implements **OAuth 2.0 Authorization Code flow with PKCE (RFC 7636)** — the same pattern used by `gh auth login`, `gcloud auth login`, etc.

Step by step:

1. The CLI generates a random **PKCE verifier** (32 random bytes, base64url-encoded) and a corresponding **challenge** (`base64url(sha256(verifier))`). It also generates a random `state` value for CSRF protection.

2. The CLI binds an HTTP listener to `127.0.0.1` on a free port. This listener will receive the OAuth callback.

3. The CLI constructs the `/authorize` URL:
   ```
   https://<iam>/auth/realms/<tenant>/protocol/openid-connect/auth
     ?response_type=code
     &client_id=ide-integration
     &redirect_uri=http://localhost:<port>/checkmarx1/callback
     &scope=openid+offline_access
     &state=<state>
     &code_challenge=<challenge>
     &code_challenge_method=S256
   ```

4. The CLI opens this URL in the user's default browser (via `rundll32` on Windows, `open` on macOS, `xdg-open` on Linux).

5. The user authenticates with Checkmarx One IAM in the browser (credentials + MFA, or silent SSO if already signed in).

6. IAM redirects the browser to `http://localhost:<port>/checkmarx1/callback?code=<code>&state=<state>`. The local listener captures the code, validates the `state` matches what we sent (CSRF check), and signals the main goroutine.

7. The CLI sends the captured `code` plus the original PKCE `verifier` to IAM's `/token` endpoint. IAM validates that `sha256(verifier) == challenge`, and if so, returns:
   - An `access_token` (short-lived, ~5 min)
   - A `refresh_token` (session-bound, ~9-12 hours)
   - Token metadata (expires_in, scope, etc.)

8. The CLI saves the `refresh_token` to `~/.checkmarx/checkmarxcli.yaml` under the `cx_apikey` key — the same key used by the existing API-key-based flow.

9. Every subsequent `cx <command>` reads this token from the config file and uses it to obtain fresh access tokens for API calls via the standard `refresh_token` grant.

### Why PKCE specifically

PKCE prevents authorization code interception attacks. Even if an attacker captures the authorization code in transit (or via a malicious browser extension), they can't redeem it without the original verifier — which only lives in the CLI process's memory. This is the security mechanism that allows OAuth public clients (no client secret) to be safe.

### Why `localhost` instead of `127.0.0.1`

Keycloak does literal string matching on the redirect URI whitelist. The `ide-integration` Keycloak client is whitelisted for `http://localhost:*`, not `http://127.0.0.1:*`. We bind the listener to `127.0.0.1` (loopback-only, secure) but advertise the redirect URI as `localhost` because the browser resolves localhost to 127.0.0.1 locally before connecting.

### Why `ide-integration` as the client_id

The `ide-integration` Keycloak client is configured for browser-based OAuth flows (Standard Flow + PKCE + localhost callback). It's the same client the Checkmarx One VS Code extension uses successfully. The legacy `ast-app` client is not configured for browser flows and would reject our callback URI.

---

## Further Reading

- [OAuth 2.0 Authorization Code with PKCE (RFC 7636)](https://datatracker.ietf.org/doc/html/rfc7636)
- [OAuth 2.0 for Native Apps (RFC 8252)](https://datatracker.ietf.org/doc/html/rfc8252)
- [Checkmarx One CLI Documentation](https://checkmarx.com/resource/documents/en/34965-68620-checkmarx-one-cli-tool.html)
- [Checkmarx VS Code Extension](https://github.com/Checkmarx/ast-vscode-extension) — uses the same `ide-integration` OAuth flow this guide describes