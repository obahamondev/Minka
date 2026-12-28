# Codex worker boundary

The controller accepts a single bounded turn per runtime invocation. The [App Server wire guide](https://developers.openai.com/codex/app-server) defines the handshake and thread/turn messages. Minka correlates request IDs and terminal thread/turn identifiers. It validates final JSON using a caller-supplied contract. An unavailable usage count remains unknown. A role may resume only its own attempt with the same input, policy, model, workspace and account scope.

The protocol tests use a scripted peer over an in-memory pipe. The Linux launcher requires a dedicated immutable root filesystem, a pinned Codex executable, private checkout, explicit authorization callback and a working user/network namespace probe. It has no network or host credential mounts. A separately reviewed model access boundary is required for a live session. Do not mount a personal credential directory or relax namespace policy to make a test pass.

The local example runs only controller-generated Go templates with fixed inputs and fixed command arguments. It is not a runner for untrusted repositories. A Git checkout is used to measure candidate identity and never treated as an isolation boundary.
