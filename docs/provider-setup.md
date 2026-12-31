# Check access before onboarding

Run `minka access-check` locally as the operator. It prints JSON with the three callback URLs, protocol names, missing registrations and optionally the state of one named tracker grant. It runs without a database, account login or network. It reads the supplied registration and binding metadata. It checks secret file metadata without opening the secret files.

## Prepare the two registrations offline

```sh
umask 077
minka access-check -form -origin "$ORIGIN" > registration.html
```

Open the file locally. It accepts public identifiers, displays the precise callback and drafts one login entry and one **read-only** tracker entry. It makes no network calls. Switch between English and Spanish. Save only reviewed JSON on the operator host. Close the page to discard inputs. Never send a populated form, private identifier, credential or grant file to a public repository. The form has no write or consent option. The operator must validate IDs with the provider and must not replace an existing registration or reset its revision to 1.

| Test login | Open from an operator account | Minimum public details |
|---|---|---|
| Google | [Google Auth Platform](https://console.cloud.google.com/auth/clients) → dedicated TEST project → web application | Client ID and exact Google redirect URI. Permit only the intended tester, `openid` with PKCE. |
| GitHub | [Developer settings](https://github.com/settings/developers) → dedicated OAuth App | Public client ID, exact HTTPS home and GitHub callback, PKCE, no requested scopes. Keep repository permissions separate. |
| Microsoft | [Entra](https://entra.microsoft.com/) → App registrations → single-tenant web app | Directory ID and application ID as lowercase UUIDs, exact Microsoft callback and `openid` with PKCE. No Graph data permissions. |

Install approved client secrets through the operator's private channel. Change `PRIVATE_PATH` in each entry to the absolute private directory. Merge only the selected keys in the operator JSON. Keep each secret in a distinct regular 0600 file owned by the service account, with no links. Use one canonical HTTPS origin and TLS certificate trusted by the test browser. The operator first creates the local user. In Settings, start a link from the intended account, reconfirm the local password and check the masked provider identity before confirming. Sign out, then use the provider login. Check `GET /api/v1/session`, rotate once, and verify that the old cookie fails. Revoke the session and verify HTTP 401. Retain the controller SHA, outcome, provider, time, pseudonymous audit references and response codes. Do not retain callback URLs with query parameters, identity claims, cookies or headers.

For GitHub use one designated test repository with read access to Metadata, Contents and Issues. For Jira use a site label and one browsable project with an optional board. For Linear use a read key limited to the selected team and optionally a project. Obtain immutable numeric IDs or team IDs independently. Use the reviewed branch head. Jira and Linear do not attest to the Git repository. Place each read credential only at its unique private `read_ref` in a 0700 grants directory. Grant files and `bindings.json` are 0600. Restart on approved registration changes. Check a synthetic issue only after a successful connection test and explicit owner designation. A new issue, update or status publication needs separate authority. Removing a reference blocks further operations. Revoke the grant upstream as well.

## Opt in to a public network check

```sh
minka provider-check -provider google
minka provider-check -provider microsoft -tenant "$TEST_DIRECTORY_ID"
minka provider-check -provider github-issues -repo "$PUBLIC_TEST_REPO" -branch "$BRANCH" -sha "$REVIEWED_SHA"
```

Each command contacts only the selected public provider, without a login, cookie, token or saved configuration. Anonymous discovery and repository reads honor the host HTTPS proxy configuration. No provider secret passes through this preflight. The private login client requires a direct, approved TLS path to discovery, keys and token endpoints. Do not infer that this path works from the public check. The OIDC check validates the published issuer, endpoints, signing algorithm, authorization code and OpenID support. It reports S256 advertisement separately. Missing advertisement cannot establish PKCE. The GitHub check reads repository status, the issues endpoint and the named branch at an exact SHA. Use it only for public repositories. A changed head must be reviewed again. The output omits issue data and access rights. `controller_sha` requires a clean VCS-stamped binary. Keep the JSON private. Neither check grants Minka a scoped connection, tests a callback or authorizes an external effect.

## GitHub TEST without issue creation

For one existing, private synthetic GitHub issue use the [temporary Mac reader](#one-issue-on-a-stopped-test-installation). **I2** can run under the existing local TEST owner without OAuth, a public callback or a new app. The OAuth instructions below apply to **I1**. A connector linked to another application cannot lend Minka its credentials.

For the wider, hosted exercise get one owner decision covering the dedicated TEST origin, named testers, the repository and the read of a synthetic page. The reader can see up to 50 issues per page plus dependency lookups. Use a repository containing only designated test data. Reserve the reviewer as a separate admin or owner. Keep all credentials and local IDs in the operator channel.

| Purpose | Minimum registration and data |
| --- | --- |
| A. Sign-in | [Dedicated OAuth App](https://github.com/settings/developers) with homepage `$ORIGIN` and callback `$ORIGIN/api/v1/auth/github/callback`. Use `github.client_id` and absolute `github.client_secret_file` in the private login file. Require state and PKCE S256. Request no scopes. Identify the account by the numeric ID from `GET /user`. Avoid previously consented broader scopes. GitHub Actions OIDC is separate. |
| B. Issue reader | [Separate fine-grained grant](https://github.com/settings/personal-access-tokens) for the single repository with Metadata, Issues and Contents read only. Record `owner/repo`, numeric repository ID, branch, exact 40-character SHA and a designated existing synthetic issue. Use settings → registration details for the workspace, project and actor IDs. |
| C. Future creation | Excluded. Require separate explicit approval for one effect and its preview digest. Only a distinct user credential with appropriate issue write permission and a numeric `/user` match to `publisher_id` could qualify. Installation tokens cannot satisfy this user check. |

The offline form above generates the two metadata files. Use a single entry in `$GRANTS/bindings.json` with `workspace`, `project`, `actor`, `alias`, `provider` set to `github`, `scope` and `repository` both set to the approved `owner/repo`, `resource_id` as a decimal string, positive integer `revision`, `branch`, `base_sha` and unique `read_ref` ending in `.ref`. Leave `create_ref` and `publisher_id` absent. Keep the registration file, client secret, binding file and individual reference private, regular and mode 0600, each inside the appropriate 0700 directory.

Run the first command offline after the operator installs the approved metadata. A successful check reports zero provider requests. The second command starts the TEST service only after authorization, with a trusted TLS origin and a fresh observation path. Bootstrap and link the tester in a prior setup session. Use a clean VCS-stamped controller with the console embedded.

```sh
set -eu
umask 077
minka access-check -origin "$ORIGIN" -login-providers "$LOGIN_FILE" -require-login github \
  -tracker-bindings "$GRANTS" -workspace "$WORKSPACE" -project "$PROJECT" \
  -actor "$ACTOR" -alias "$GRANT"
minka serve -mode hosted -listen "$LISTEN" -origin "$ORIGIN" \
  -tls-cert "$TLS_CERT" -tls-key "$TLS_KEY" -state "$CONTROL" \
  -login-providers "$LOGIN_FILE" -tracker-bindings "$GRANTS" \
  -observe "$PRIVATE/github-test.jsonl"
```

1. Sign in once through the callback. Verify the selected local user. Renew once and reject the old cookie. Keep the GitHub login separate from the reader.
2. In the designated project check the connection and verify the numeric repository ID, branch and head. Follow the [read import sequence](specs/trackers.md#private-control-api) with exact origin, CSRF and one idempotency key per intention. Confirm a single observed revision. Expect `read_import`, `tracker_write=false` and `execution_authorized=false`. Replay the identical confirmation with its original key and session to get the same ticket. A fresh key on the already imported observation must fail with HTTP 409. Read the page again for independent local correlation.
3. Preserve the registration metadata. With a still-valid probe, withdraw the private reader reference and revoke upstream according to the approved test. Verify `check_access` and rejection of a new sync. Sign out and verify HTTP 401. Keep the session and credential material out of the evidence.
4. Stop cleanly. Save the observation digest independently, then use the collection command below with `LOGIN=github`, the **local** ticket ID in `TICKET` and `github-test.jsonl` as the input file. Compare with provider records privately.

```sh
SHA=$(minka version | jq -er 'select(.modified == false) | .commit')
PIN=$(minka service-report -commit "$SHA" < "$PRIVATE/github-test.jsonl" | jq -er '.digest')
```

This reader exercise covers part of I1 and I2. It does not authorize a provider edit. A [disabled worker comparison](specs/handoff-review.md) has additional eligibility checks and cannot use a withdrawn reference.

### Isolated sign-in rehearsal without a tunnel

The packaged `minka local` operator has a synthetic source catalog only. For an authenticated reader exercise in a clean development checkout with the Nuxt bundle built and a sandbox-capable Chromium installed, set `CHROMIUM_BIN` to that browser's executable. Run `MINKA_TRACKER_BROWSER=1 go test -count=1 -run '^TestTrackerBrowserImport$' ./internal/console`. This launches the HTTPS control plane with a test-only, in-process GitHub transport. It checks reader selection, repository identity, review, import, unchanged replay, a second-key conflict, an upstream edit and loss of access. Neither an OAuth callback nor a live tracker receipt can result.

**I1 can proceed without an issue reader.** An expired tracker grant affects I2. It cannot explain a local password refusal or a GitHub identity callback. The login button uses the existing **Minka** account to start a link. A rejected confirmation triggers one session read. The console preserves that session only if the user and CSRF value both still match. It never resends the password. Never send a password, callback URL with parameters or token in a report.

```sh
go test -run '^TestHostedGitHubLoopbackDenial$' ./cmd/minka
go test -run '^TestGitHubAccessBoundaries$' ./internal/console
```

The first exercise runs a disposable TLS 1.3 listener on IPv4 loopback. Only its test client trusts the generated leaf. It rejects an opaque origin, a different origin and a mismatched Host with 403. It inspects the GitHub authorization URL locally, then verifies that denial consumes the challenge, replay fails and no session exists. The second exercises the HTTP API, cookies, SQLite, explicit confirmation, PKCE, renewal, logout and a separate issue import. Its provider exchange and issue transport run in-process. Both exercises leave live verification pending.

For an authorized real test, use a **dedicated operator-controlled TEST hostname** that already resolves to loopback on the tester's machine and has a certificate trusted by the browser for that exact name. The browser follows the GitHub redirect on the same machine. No public Minka listener is required. The local process still needs outbound HTTPS for the official code exchange and numeric user lookup. Use an explicit non-default HTTPS port and the same scheme, name and port throughout, including the registered homepage and [callback](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps#redirect-urls). The callback path is `/api/v1/auth/github/callback`. No wildcard, forwarding service, certificate exception, CA installation or shared application. If that name, trust chain or registration is unavailable, stop before any provider action. A registration change needs owner review.

With those prerequisites and explicit authorization, these commands start just the identity path. Confirm that the private login file contains only the dedicated GitHub entry. The `hosted` mode selects the exact HTTPS origin while `-listen` keeps this process private.

```sh
set -eu
umask 077
ORIGIN="https://${TEST_HOST}:${TEST_PORT}"
minka access-check -origin "$ORIGIN" -login-providers "$LOGIN_FILE" -require-login github
minka serve -mode hosted -listen "127.0.0.1:${TEST_PORT}" -origin "$ORIGIN" \
  -tls-cert "$TLS_CERT" -tls-key "$TLS_KEY" -state "$CONTROL" \
  -login-providers "$LOGIN_FILE" -observe "$PRIVATE/identity.jsonl"
```

In a separate terminal use `minka service-check -origin "$ORIGIN" -commit "$SHA"` with the clean build SHA. Start the login and link on that origin. Consent occurs only on GitHub. The callback, completion and session return to the exact Minka origin. The owner confirms the intended identity personally. Confirm renewal, logout and the rejected old sessions. Stop the service and collect I1 using only `-login github` and the exact window digest. Independently match the dedicated provider's sanitized authorization record. The local collector alone never certifies a live provider.

For I2, require a current, separately approved read-only grant before making a request. Keep the existing synthetic issue. Use the previous section's read-only flow and an independent readback. Same-key replay returns the same local ticket, a new intent for that issue returns 409, and losing the reader must block synchronization without breaking identity. Do not treat expiry as a successful revocation test. No sign-in grant conveys tracker access, and no reader permits issue creation.

## Collect a private access observation

Use a dedicated test installation and one explicitly authorized actor. Record the exact clean build, trusted origin and approved grant. Add `-observe "$PRIVATE/test.jsonl"` to the normal console startup. Keep that new file and its parent private. The [service window instructions](operations.es.md#ventana-de-servicio-y-trazas-locales) explain capture and sealing.

1. Confirm the identity link from an existing account. Sign out. Complete **one** login with the selected provider in the sample. Check session rotation and denial of the old cookie. Use a second subject to test cross-project denial, including exports and SSE.
2. For a permitted tracker test, select its registered project and verify the read grant. Sync the designated page, review and import only the approved synthetic item. Re-read that page after intake. A live edit, creation or publication requires separate permission. After a permitted edit verify a review proposal and repeat the read to check deduplication. Reconcile an uncertain write by reading its marker. Never replay it on a timeout.
3. Sign out, check HTTP 401 and stop the server cleanly. Save the window digest in an independent operator record. Leave the same public binding metadata in place. Collection works after withdrawing credential files. Use the same operator binary and the original stopped directory before removing the actor's project role.
4. Run the command below. Use only `-login` to collect identity evidence independently. For tracker evidence use `-ticket` and `-tracker-bindings` together. The ticket is the local ID. The collector never sends a provider request.

```sh
minka access-evidence -state "$CONTROL" -digest "$PIN" \
  -workspace "$WORKSPACE" -project "$PROJECT" -actor "$ACTOR" \
  -login "$LOGIN" -ticket "$TICKET" -tracker-bindings "$GRANTS" \
  < "$PRIVATE/test.jsonl" > "$PRIVATE/access.json"
```

The reader requires exclusive access to the original private control directory. It checks membership and ticket creator, configuration revision, recorded issuer login, event and receipt bindings as applicable. The response reference uses a fresh trace ID. It stays out of the exported OTLP spans. An unrelated window, local password login alone, wrong grant, stale target or missing acknowledgement cannot produce the corresponding observation. A tracker result of `read_import` means intake by reading. `verified` means a stored creation receipt. After a lost acknowledgement the original ticket can predate the window. The verified receipt must belong to the window. `prior_lost_acknowledgement` records an earlier uncertain outcome, never a second publication. A later scoped read requires a matching item on the last successful page after intake. Separate renewal, logout and revocation counts are per actor. They do not prove cookie continuity.

Keep this receipt private. It contains scoped references, categories, times and counts. Compare it independently with the provider audit, issue history and denial checks. A digest detects byte changes relative to a trusted pin. A local collector cannot authenticate its own upstream or certify an external E2E run. `live_verified` therefore remains false even after a successful collection. `TestPrivateAccessObservationBoundToActorTicketAndWindow` covers the local correlation with synthetic upstream responses.

## Check the installed metadata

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

## One issue on a stopped TEST installation

The owner uses `GitHub.command` in a versioned Mac package. Keep `Start.command` for a separate **synthetic** workshop. Neither shell can authorize a worker. This reader requires macOS 14+, Apple Silicon and the system Python 3 from Apple's developer tools. The Go controller and WebKit verify the private leaf on the ephemeral IPv4 loopback port. No system certificate, trust exception, public host, port forwarding or web sign-in is involved.

An operator installs a **metadata-only** `request.json` at `~/Library/Application Support/Minka Reader/` with directory mode 0700 and file mode 0600. Never include a token, account password or credential reference in this file, the distribution or a screenshot.

| Field | Required value |
| --- | --- |
| `controller_sha` | Exact 40-character verified revision shared by the clean controller and UI |
| `control` | Canonical absolute path to the stopped TEST control directory, owned privately by this account |
| `deadline` | Approved absolute UTC cutoff in Unix seconds, checked again when starting |
| `owner_id`, `number`, `id` | GitHub numeric repository owner, issue number and immutable numeric issue ID |
| `registration.workspace`, `project`, `actor` | Existing TEST workspace, project and sole owner IDs, each inside `registration` |
| `registration.alias`, `scope`, `resource_id` | Registered reader alias, exact owner/repo and decimal repository ID as a string |
| `registration.branch`, `base_sha`, `revision` | Literal branch, independently reviewed branch tip and positive integer registration revision |

1. Check the downloaded package's independent digest. In the package directory run `bash GitHub.command --check`. It verifies the signed binaries, matching assets, exclusive access, schema, ownership and compatible local policy, with no login or token. It does not migrate the database or contact GitHub. An active session, extra owner, other project, changed branch or incompatible plan blocks the check. Preserve the installation and resolve the discrepancy before proceeding.
2. Only the authorized repository owner should create a [fine-grained personal access token](https://github.com/settings/personal-access-tokens/new) for **only this repository**, shortest offered expiry, **Metadata, Issues, Contents read-only**. Confirm that no account or write permission is selected. This repository-level grant is broader than one issue. Minka further restricts requests to three exact GETs per check or sync: repository identity, the pinned ref and the one issue. It neither enumerates issues nor follows redirects or dependency links. A token prefix cannot attest to permissions. Preserve separate sanitized provider evidence and revoke immediately after the exercise.
3. Run `bash GitHub.command` and enter the new token only in its hidden local prompt. A private pipe supplies it to one process, with a 30-minute maximum or the earlier cutoff. A consumed registration cannot be reused. Never put the value in a shell command, chat, browser or file. In the native window sign in with the existing local Minka TEST account. Check the issue, owner/repository, branch, base and local-only policy. Pin only on first setup.
4. **Verify issue → Sync → Import issue → Use editable TEST criteria → Preview import.** Edit the local draft as needed. Remote text stays out. The issue state and unresolved dependencies remain visible. Explicit confirmation creates a single local ticket. The browser compares the acknowledged command with its original key, then with a fresh key. The server requires the same actor, prior body, ticket and sealed import for either comparison. A comparison cannot create a new ticket. Look for the matching HTTP 200 and HTTP 409 in the inspector. Interrupted checks stay unconfirmed. Inspect the board before any retry.
5. **Return to issue → Sync.** Match issue ID, revision and SHA to an independent authorized read. Revoke the fine-grained token **in GitHub**. While the local grant and probe are still valid, sync once more. Verify unavailable access, hidden provider data and one durable ticket. A provider denial by itself does not establish revocation. A timeout or expiry does not qualify. Sign out and quit. Quitting clears the local session and stops the listener, but does not revoke the upstream token.
6. The corresponding private `read-*` folder holds the single-use metadata, public leaf, preflight, sanitized HTTP window and report. After an eligible import it also contains `access.json` with the commit, window digest and historical `tracker.single_issue` checks. A failed sync clears the current probe. No current access is inferred from earlier successes. Keep the independent provider observations separate. All local records say `live_verified=false`. The records do not prove I1, authorize transfer to a worker or qualify a cloud release.

In builds that display **Compare import receipt**, match the first hash with the Terminal's **Import** line and `tracker.import_reference` in the private report. This stable reference binds the observed issue metadata, local draft and revision, creator, workspace, project, policy and registration. A later approved revision gets a new reference. Neither a sync nor denial rewrites the earlier observation. The HTTP window's `receipt_reference` is a separate observation. Older packages retain their existing proof format. Do not repin a pending session or replay it to get the extra field.

For a reproducible offline recheck use `minka access-evidence -single-reader -state "$CONTROL" -tracker-bindings "$SESSION_DIR" -workspace "$WORKSPACE" -project "$PROJECT" -actor "$ACTOR" -digest "$PIN" < "$SESSION_DIR/http.jsonl"` with the same clean executable and observed digest. The current directory must be stopped. The command resolves exactly one import under that grant. It will not infer identity from another profile.
