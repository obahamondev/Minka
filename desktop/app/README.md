# Minka for Apple Silicon

Open **Minka** in Applications. No Terminal session, browser login or cloud account is needed. Requires macOS 14 or later and Apple's Git tools. The package brings its pinned Go compiler. This personal build uses ad hoc signatures. It is not notarized. Keep Gatekeeper enabled.

Use **⌘1** to create a synthetic ticket and **⌘2** to review its manifest. After approval the controller builds the local template, checks the same revision independently, and waits for a separate release decision. A release runs on loopback only. Roll back to stop the process and inspect its evidence. These two isolated local sessions demonstrate review policy. They do not identify two independent humans. AWS is a plan. Use Help for the three-minute walkthrough.

Quit with **⌘Q**. Launch again to recover the workspace. **Workspace → Archive and start fresh** stops local work and moves the original journal into a new archive under `~/Library/Application Support/Minka Studio`. Data in other profiles is never imported or removed. An active service is not republished during restart.

## Private build

Run `bash desktop/app/package.sh /absolute/controller-kit /absolute/empty-0700-directory SHA256_OF_KIT_SHA256SUMS` on Apple Silicon from a clean tree. The native host embeds the verified controller from `desktop/build.sh`. Only changes to desktop code and documentation can use a previous controller digest. Keep both identities from Resources/Runtime.json.

For isolated QA, use LaunchServices with a fresh uppercase UUID and the arguments `--rehearse UUID`, followed by `--check-resume UUID`. The UUID is a namespace under the current temporary directory, never a user-supplied path. The rehearsal refuses any previously created directory. Status and content snapshots contain only the synthetic workspace. No host session, command-line password or system capture permission is used.

## Read the architecture

Open **Design → Architecture**. Select the local contract to inspect its versioned HTTP edge and the three acceptance checks. Use **AWS service** or **AWS QA** to compare the separate proposed CDK targets. Choose an icon for its purpose. Expand the diagram, then use Esc to return to the same control. A template mismatch disables the cloud diagram. A service image digest appears only after the corresponding local build and checks. Neither overlay changes the sealed design or grants a cloud release.
