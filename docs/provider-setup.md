# Check access before onboarding

Run `minka access-check` locally as the operator. It prints JSON with the three callback URLs, protocol names, missing registrations and optionally the state of one named tracker grant. It runs without a database, account login or network. It reads the supplied registration and binding metadata. It checks secret file metadata without opening the secret files.

For a first install, choose the exact public HTTPS origin used by your installation. The local default is `https://127.0.0.1:8443`. Register only a callback accepted by the chosen provider for the intended deployment.

```sh
minka access-check
minka access-check -origin "$ORIGIN" -login-providers "$LOGIN_FILE" -require-login github
```

Use the [login registration guide](specs/login-providers.md). Google and Microsoft use OpenID Connect and PKCE. Microsoft requires the single tenant ID. GitHub uses an OAuth App with PKCE. Each registration needs its own private client secret file. Store registrations away from source trees, model workspaces, temporary exports and tracker grants.

For a tracker, sign in, select or create a workspace and project, then choose the provider in Settings. Expand **Registration details** to find your actor ID and the two scope IDs. Share them only with the authorized operator. Prepare one [tracker grant](specs/trackers.md#private-control-api) for this exact actor and destination. The application never asks you to paste a login or tracker credential into a form.

```sh
minka access-check -tracker-bindings "$GRANTS" \
  -workspace "$WORKSPACE_ID" -project "$PROJECT_ID" -actor "$ACTOR_ID" -alias "$GRANT"
```

Use `-require-create` only when you intend to publish an issue after an explicit preview. A missing creation grant still allows read-only import.

| Result | Operator action |
| --- | --- |
| `registration_required` | Register that provider and supply its client metadata, or use a local account. |
| `scoped_grant_required` | Confirm all four identifiers with the actor. The command never enumerates other users' grants. |
| `reference_unavailable` | Check file owner, regular file type, mode 0600, no symlinks or hard links, size and revocation. Keep the grants directory at 0700. |
| `not_configured` | No separate creation reference. Use import or register an approved publisher separately. |
| `metadata_checked` | Start the operator service with these exact files, then verify the login or test the selected tracker connection with consent. |

Exit 1 means a required registration, reference, scope or input is missing or invalid. Exit 0 covers the selected file metadata only. An empty install leaves unrequested providers optional. `live_verified` remains false and `provider_requests` remains zero. Secret content, discovery, sign-in, remote scopes and revocation must be tested separately. After changing an operator registration, restart with the reviewed configuration. An issue write requires its own explicit confirmation even after successful sign-in and connection.

The command never grants access to Codex or a worker. Keep the official model session entirely separate.
