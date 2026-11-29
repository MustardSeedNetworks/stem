# Code index

## Authentication state

The administrator account (password hash, TOTP secret, passkeys, passkey user
handle) is kept by foundation's `pkg/credstore` in `<datadir>/auth`, sealed with
AES-256-GCM under a key of its own. `internal/auth.Manager` holds a working copy
for the login path; `NewManagerFromStore` loads it, and every change (`Claim`,
`ReplaceCredential`, the TOTP enrolment through foundation's `pkg/totp`,
`SavePasskey`) is committed to the store before the copy changes. Tokens carry
the store's account epoch, so recovery ends every session. The lockout,
password policy, TOTP and `auth.forbidden` mechanisms are foundation's
(`pkg/lockout`, `pkg/passwordpolicy`, `pkg/totp`, `pkg/authlog`); stem keeps
the limits and the policy context. `internal/api/server.go` takes the instance
lock, then opens the store (refusing one it cannot read, never falling back to
unclaimed), the setup-code directory `<datadir>/setup` (foundation
`pkg/setupcode`) and the recovery directory `<datadir>/recovery` (foundation
`pkg/recovery`). Nothing is read from the environment: an unclaimed daemon is
claimed with the setup code or by `stem setup` (`cmd/stem/cmd_setup.go`).
Recovery replaces the password and clears the TOTP secret and passkeys in one
write.
