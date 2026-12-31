# Interactive login providers

The [project identity contract](project.md#identity-and-project-setup) uses a persistent Minka user ID. Each external login resolves to one exact issuer and subject explicitly linked to a provisioned user. It does not create an account from a matching email, add workspace membership, connect a tracker, authorize Codex or grant publishing permissions.

| Provider | Protocol and request | Stable identity |
|---|---|---|
| Google | OpenID Connect authorization code with PKCE and `openid` | `https://accounts.google.com` and the verified ID token's `sub` |
| Microsoft | Single-tenant OpenID Connect v2 with PKCE and `openid` | `https://login.microsoftonline.com/{tenant_id}/v2.0` and `sub`. The token's `tid` must match the configured tenant |
| GitHub | OAuth App authorization code with PKCE, no requested scopes, then `GET https://api.github.com/user` | `https://github.com` and the positive decimal account ID. Renames keep the same identity |

GitHub Actions OIDC is a separate workload identity. Use a dedicated GitHub OAuth App for sign-in. Previously authorized scopes can carry over on GitHub. The adapter rejects additional scopes and performs no repository operations. Use a separately scoped [tracker binding](trackers.md) for issue access.

## Configure an installation

Omit the provider file to disable external login. This makes no discovery requests. Before enabling a provider, register a confidential web application for the operator's exact HTTPS origin. For an origin of `https://console.example.invalid`, the allowed callback URLs are

- `https://console.example.invalid/api/v1/auth/google/callback`
- `https://console.example.invalid/api/v1/auth/microsoft/callback`
- `https://console.example.invalid/api/v1/auth/github/callback`

Use the actual origin with no path, query or fragment. Supply only providers with approved registrations. The following JSON describes the private configuration file. The bracketed values are instructions to replace, not working credentials.

```json
{
  "google": {
    "client_id": "<Google web app client ID>",
    "client_secret_file": "<absolute private Google secret file>"
  },
  "microsoft": {
    "client_id": "<Microsoft application client ID>",
    "tenant_id": "<lowercase directory tenant UUID>",
    "client_secret_file": "<absolute private Microsoft secret file>"
  },
  "github": {
    "client_id": "<GitHub OAuth App client ID>",
    "client_secret_file": "<absolute private GitHub secret file>"
  }
}
```

Use canonical absolute paths outside the repository and every agent checkout. The configuration and each referenced secret must be separate regular files owned by the service user, mode `0600`, without symlinks or hard links. Keep the parent directory private. Each secret file contains just the registered client secret on one line. Rotate through the operator's credential manager, then restart the service to reload the directory. Never supply a personal access token, a browser profile or a CLI credential file.

Google and Microsoft discovery uses the fixed issuer and validates the token, authorization and signing-key endpoints against the provider's allowed HTTPS URLs. Microsoft requires a specific tenant, excluding `common` and `organizations` as issuers. The adapter rejects provider redirects, bounds response sizes, pins RS256 for ID tokens and checks signature, issuer, single exact audience, expiry, issued-at time, nonce, authorized party and access-token hash when present. Provider metadata changes outside these constraints require review. The adapter uses direct HTTPS with the system trust store and does not inherit proxy settings.

## Server handoff

1. Load `loginprovider.Open(ctx, path, origin)` at startup. Invalid registration or discovery fails closed. Expose only the configured names from `Names()`.
2. Invoke `Begin(provider)` to create fresh state, a PKCE verifier and an OIDC nonce. Keep the verifier and nonce server-side. Bind a short-lived single-use state to the initiating browser, exact provider and callback. Send the browser to `Flow.URL` only.
3. Require a single valid callback code and state. Reject provider errors, missing bindings, expired requests, mismatches and replay. Atomically consume the matching browser-bound request before calling `Finish(ctx, provider, code, nonce, verifier)`. The nonce and verifier come from server state. GitHub OAuth has no ID-token nonce.
4. Resolve the resulting issuer and subject to a provisioned user before issuing a new Minka session. After exchange, redirect to `/api/v1/auth/complete` without a code or state. This public landing response supplies only the same-origin session URL. Request it separately so the browser can send the Strict cookie. Only a validated session establishes login. Recheck ordinary tenant authorization on every operation. Do not persist provider access tokens, log callback queries or return upstream error bodies.

A single provider refusal bound to the current browser, state and provider consumes that login or linking challenge. Ambiguous responses and unrelated cookies cannot cancel another request. Validate any supplied response issuer against the configured issuer before code exchange. Recheck the deadline after exchange. The linked identity lookup, session issuance and provider-specific audit event commit together. The event stores only the actor, provider action, hashed identity and time. Browser denials return to a fixed local retry message. The API returns 401. The consent URL allows only `openid` for OIDC or no user scopes for GitHub, with `select_account` as the sole optional prompt.

## Link an external identity to a local account

The v4 migration retains existing issuer and subject mappings. Trusted command-line provisioning remains a separate operator action that relies on independent identity verification. For self-service linking, the person must have an active Minka session and confirm their local password. Use the same HTTPS origin throughout.

1. `GET /api/v1/auth/links` returns configured providers and each provider's `linked` flag for the current account. It does not search other accounts.
2. After the user chooses a provider, `POST /api/v1/auth/link/{provider}/start` with a JSON `password` field, the current `X-CSRF-Token` and the exact Origin. Never put the password in a URL, analytics, command cache or log. The server rate-limits reauthentication and binds a fresh PKCE flow to this exact session for up to five minutes. Send the browser to the returned `authorization_url`. A second attempt supersedes the previous pending link.
3. The standard provider callback verifies single-use state, the Lax flow cookie, provider, session validity and the nonce for OIDC. The provider account selection request is separate from ordinary login. The callback redirects to `/api/v1/auth/complete` without creating a session or linking an account.
4. From the same origin, refresh `GET /api/v1/auth/links` with the original Strict session cookie. Only the initiating session can see `pending` with a masked `subject_hint`, `expires` and `confirmation_id`. Show the provider and hint to the user and ask for confirmation.
5. After confirmation, `POST /api/v1/auth/link/{provider}/confirm` with JSON `confirmation_id`, the same session, Origin and CSRF header. A successful response contains `linked` set to true. Conflicts never replace or transfer an identity. Replay, expiry, rotation, logout and revocation invalidate a pending confirmation. Restart the flow after any of these changes.

The login provider directory checks the current issuer before showing or approving a pending link, including the registered Microsoft tenant. The public API never returns an access token or a full external subject. No tracker permission, workspace role or Codex authorization follows from linking.

## Revocation during sign-in

`minka user revoke` fences an in-flight password check and outstanding login challenges for that user, including across a restart. A provider challenge uses a five-minute window. A revocation recorded in the same UTC second as the challenge requires a new sign-in after that second. Identity links remain in place. A new authentication is allowed. To withdraw access permanently, revoke the upstream grant and remove the relevant memberships through the approved operator process.

## Verification boundary

`go test -race ./internal/loginprovider` exercises discovery, a signed local ID token and JWKS, nonce and issuer checks, wrong tenant, stale or wrong audience, PKCE, GitHub ID lookup, scope rejection, redirects and private-file validation. The transport is in memory. The console's `TestLinkUpgradePreservesV3Identities` exercises an existing account through migration, callback and authenticated session lookup. The remaining `TestLink` cases cover reauthentication, one-time confirmation, session isolation, expiry, collision and revocation. Real app registration, provider consent, hosted callback routing and a live user sign-in require operator-provisioned clients and a separate approved test.

## Release acceptance revision 03
[R3](production-readiness.md#r3--identity-onboarding-and-tracker-sync) requires real authorized Google, GitHub and Microsoft sign-in, callback, session and tenant authorization checks with explicitly provisioned clients. If a provider is not configured or approved, show unavailable/needs setup, never a fake authorization or raw token.
