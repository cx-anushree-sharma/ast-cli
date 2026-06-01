# OAuth Login: Session Modes & Logout Guide

This guide covers the **`cx auth login`** browser-based OAuth flow, its **three session-storage modes** (`--session`), and the universal **`cx auth logout`** command.

> If you just want to log in and start running commands, jump to [Quick Start](#quick-start). If you want to understand *where your token is stored* and *how to pick the right mode*, read [The Three Session Modes](#the-three-session-modes).
>
> For the deep dive on the OAuth/PKCE flow itself (what a refresh token is, lifetimes, troubleshooting the browser handshake), see the companion [AUTH_LOGIN_GUIDE.md](AUTH_LOGIN_GUIDE.md).

---

## Quick Start

```powershell
# Default mode — token saved to ~/.checkmarx/checkmarxcli.yaml, works in every shell
cx auth login --tenant <your-tenant> --base-auth-uri https://<region>.iam.checkmarx.net
```

Your browser opens, you sign in (with MFA if required), and the terminal prints `Authenticated. Token saved to ...`. Every subsequent `cx` command authenticates automatically.

To log out from anywhere:

```powershell
cx auth logout
```

---

## The Three Session Modes

`cx auth login` writes your refresh token to **one** storage location, chosen by the `--session` flag. All three modes complete the *same* OAuth browser login — they differ only in **where the resulting token lives** and **which shells can see it**.

| Mode | Flag | Where the token is stored | Visible to | Survives shell close? | Survives reboot? |
|---|---|---|---|---|---|
| **yaml** (default) | *(none)* | `~/.checkmarx/checkmarxcli.yaml` (`cx_apikey` field) | All shells on the machine | Yes | Yes |
| **local** | `--session local` | The **current shell's** `CX_APIKEY` env var only — never written to disk | Only the current shell | No | No |
| **global** | `--session global` | A dedicated file `~/.checkmarx/session_global` (perms `0600`) | All shells on the machine | Yes | Yes |

Whatever mode you pick, the CLI also records it in a small marker file `~/.checkmarx/active_mode`, so every later command knows exactly which credential to use — no guessing, no precedence surprises.

### How to choose

| Your situation | Recommended mode |
|---|---|
| Normal daily use on your own machine | **yaml** (default) — just `cx auth login` |
| Shared / multi-user machine, or you want the token gone the moment you close the terminal | **local** |
| You want one persistent login shared across many shells, but kept in a dedicated credential file separate from the yaml config | **global** |

---

### Mode 1: Default (yaml)

The backward-compatible mode. Identical to how the CLI has always stored credentials.

```powershell
cx auth login --tenant my-tenant --base-auth-uri https://eu.iam.checkmarx.net
```

- Refresh token is written to `~/.checkmarx/checkmarxcli.yaml` under `cx_apikey`.
- Every shell on the machine picks it up automatically.
- Output:
  ```
  CX_APIKEY=<token>
  Authenticated. Token saved to C:\Users\you\.checkmarx\checkmarxcli.yaml
  ```

This is what you get when you omit `--session` entirely.

---

### Mode 2: Local (current shell only)

The token lives **only** in the current shell's `CX_APIKEY` environment variable. Nothing is written to disk. Close the shell and the credential is gone.

Because a child process (the `cx` binary) **cannot** set an environment variable in its parent shell, the command *prints* a shell-evaluable assignment to stdout, and you must **wrap it** so your shell evaluates it:

**PowerShell:**
```powershell
Invoke-Expression (cx auth login --tenant my-tenant --base-auth-uri https://eu.iam.checkmarx.net --session local)
```

**bash / zsh:**
```bash
eval "$(cx auth login --tenant my-tenant --base-auth-uri https://eu.iam.checkmarx.net --session local)"
```

**fish:**
```fish
cx auth login --tenant my-tenant --base-auth-uri https://eu.iam.checkmarx.net --session local | source
```

What gets emitted to stdout (PowerShell example) is a single line that first defensively clears, then sets the variable:

```powershell
$env:CX_APIKEY = ""; $env:CX_APIKEY = "<token>"
```

> The CLI auto-detects your shell (PowerShell, fish, or bash/zsh) and formats the assignment accordingly. Informational text ("Authenticated…") goes to **stderr**, so stdout stays purely evaluable — that's why the `Invoke-Expression`/`eval` wrapper works cleanly.

**If you forget the wrapper:** the assignment line just prints to your terminal and the variable is *not* set, so the next `cx` command won't be authenticated. Re-run with the wrapper.

---

### Mode 3: Global (dedicated file, all shells)

The token is persisted to a dedicated file, `~/.checkmarx/session_global`, with owner-only permissions (`0600`). It's readable by every shell on the machine and persists across reboots until you explicitly log out.

```powershell
cx auth login --tenant my-tenant --base-auth-uri https://eu.iam.checkmarx.net --session global
```

- No `Invoke-Expression` wrapper needed — it's a plain command.
- Output:
  ```
  Authenticated. Token saved to C:\Users\you\.checkmarx\session_global (global session — persists across shells until explicit logout).
  ```

The difference from yaml mode is **storage separation**: the credential lives in its own file rather than mixed into your `checkmarxcli.yaml` config.

---

## How the CLI Resolves Your Credential

At startup, every `cx` command reads the `active_mode` marker and loads the matching credential — no precedence chain to reason about:

| Active mode | What the CLI loads |
|---|---|
| `yaml` | Reads `cx_apikey` from the yaml file (and forces it to win over any stale `CX_APIKEY` env var). |
| `local` | Uses the current shell's `CX_APIKEY` env var directly. If this shell never ran the local login, you'll get a clear "not authenticated" error. |
| `global` | Reads the dedicated `session_global` file. |
| *(no marker)* | Falls back to standard behavior: env var `CX_APIKEY`, then yaml. Fully backward-compatible. |

---

## One-Login Guarantee (the "nuke" step)

Every `cx auth login` — **regardless of mode** — first wipes the slate clean before establishing the new credential:

1. Reads any existing token from **yaml**, the **`CX_APIKEY` env var**, and the **global session file**.
2. **Revokes** each one server-side at Checkmarx One IAM (best-effort, via the OAuth 2.0 revocation endpoint).
3. **Clears** the file storages (empties yaml's `cx_apikey`, deletes the global session file).
4. Then completes the new browser login and writes exactly one fresh credential to the storage you selected.

The result: after any login there is **at most one active credential** anywhere on the machine. (The one thing the CLI can't reach is a `CX_APIKEY` env var sitting in a *different* already-open shell — but its token has been revoked server-side, so those leftover bytes are inert.)

---

## Logout

Logout is **universal — there is no `--session` flag**. The CLI reads the `active_mode` marker and cleans up whatever is appropriate:

```powershell
cx auth logout
```

This:
1. Revokes the current refresh token (from every storage location) at Checkmarx One IAM.
2. Clears the yaml `cx_apikey` field and deletes the global session file.
3. Removes the `active_mode` marker.
4. Prints a shell-evaluable line that clears `CX_APIKEY` to stdout.

### Clearing a local-mode shell

Logout can't reach into your shell to unset an env var any more than login could set one. If you logged in with `--session local`, wrap the logout the same way to clear `CX_APIKEY` from the current shell:

**PowerShell:**
```powershell
Invoke-Expression (cx auth logout)
```

**bash / zsh:**
```bash
eval "$(cx auth logout)"
```

For yaml and global mode, a plain `cx auth logout` is enough — the wrapper does no harm if you use it anyway (it just clears an env var that wasn't set).

### Logout is idempotent

Running `cx auth logout` twice is safe. If a storage file is already gone, the second run is a no-op — no error.

---

## Cheat Sheet

```powershell
# --- LOGIN ---

# Default (yaml): cross-shell, persists on disk
cx auth login --tenant T --base-auth-uri https://eu.iam.checkmarx.net

# Local: current shell only, no disk (MUST wrap)
Invoke-Expression (cx auth login --tenant T --base-auth-uri https://eu.iam.checkmarx.net --session local)   # PowerShell
eval "$(cx auth login --tenant T --base-auth-uri https://eu.iam.checkmarx.net --session local)"             # bash/zsh

# Global: dedicated file, cross-shell
cx auth login --tenant T --base-auth-uri https://eu.iam.checkmarx.net --session global

# --- LOGOUT (universal) ---
cx auth logout                          # yaml / global
Invoke-Expression (cx auth logout)      # also clears CX_APIKEY in a local-mode PowerShell shell
eval "$(cx auth logout)"                # bash/zsh equivalent

# --- VERIFY ---
cx auth validate                        # "Successfully authenticated to Checkmarx One server!"
```

---

## Where Things Live (file reference)

| Path | Purpose | Written by |
|---|---|---|
| `~/.checkmarx/checkmarxcli.yaml` | yaml-mode token (`cx_apikey`) + general config | yaml login |
| `~/.checkmarx/session_global` | global-mode token (`0600`) | global login |
| `~/.checkmarx/active_mode` | marker: which mode is active (`0600`) | every login; removed on logout |
| *(shell env)* `CX_APIKEY` | local-mode token | you, via the `Invoke-Expression`/`eval` wrapper |

> A custom `--config-file-path` is respected: the `session_global` and `active_mode` files are placed in the **same directory** as the config file you point at.

---

## Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| After `--session local` login, next `cx` command says "not authenticated" | You ran the login without the `Invoke-Expression` / `eval` wrapper, so `CX_APIKEY` was never set. | Re-run with the wrapper. |
| `invalid --session value "..."` | Typo — only `local` and `global` are valid (omit the flag for yaml). | Use `--session local`, `--session global`, or no flag. |
| Logged in `--session local` in shell A, but shell B isn't authenticated | Local mode is per-shell by design — the token never left shell A's environment. | Use `global` (or default yaml) mode if you need cross-shell access. |
| `cx auth logout` didn't clear `CX_APIKEY` in my terminal | Plain logout can't modify the parent shell's env. | Wrap with `Invoke-Expression` / `eval`. |

For browser-flow issues (`redirect_uri`, `realm not found`, token expiry, port binding), see the [AUTH_LOGIN_GUIDE.md troubleshooting section](AUTH_LOGIN_GUIDE.md#troubleshooting).

---

## Further Reading

- [AUTH_LOGIN_GUIDE.md](AUTH_LOGIN_GUIDE.md) — the full browser-OAuth login guide (flow internals, token lifecycle, all auth methods).
- [ADR_OAUTH_LOGIN.md](ADR_OAUTH_LOGIN.md) — the architecture decision record behind this feature.
- [OAUTH_FUTURE_ADVANCEMENTS.md](OAUTH_FUTURE_ADVANCEMENTS.md) — planned enhancements and known limitations.
