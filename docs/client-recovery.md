# Client recovery

The gateway persists received IRC sources and its own confirmed chat receipts in SQLite. The live view still shows at most 200 messages. Retrying a confirmed message after eviction or restart returns its original server Message-ID; changing the text under that request ID returns a conflict. A selected source remains available to an unsent decision after it leaves the live view.

Receipts are scoped to the workspace and IRC endpoint. The local lab uses a stable namespace because its ports change on restart. Existing retained messages are migrated on opening the workspace. Source context and an own-message receipt commit in one transaction; a failed write reports uncertainty instead of silently claiming a saved receipt. The journal currently retains all received sources without automatic expiry or a retention-management UI. Posted articles keep their own source snapshot independently.

IRC cannot guarantee exactly-once delivery when a message reached the server but no echo was received and persisted. Spindle only deduplicates from evidence it has. NNTP articles use stable Message-IDs and a durable outbox, so an uncertain archive post is checked before reposting.

## Terminal drafts

`spindle tui` and `spindle demo --tui` store unsent drafts in the same private JSON file under the operating system's user cache directory. The filename is derived from the gateway origin and the workspace ID. The origin is normalised first: scheme and host are lower-cased, the port is made explicit, and `localhost`, `127.0.0.1` and `::1` count as one host. So a draft kept in `demo --tui` reopens in `spindle tui --url http://localhost:7331`. A different port is a different gateway: a demo started with `--addr 127.0.0.1:0` gets a new port, and a new draft file, on every run. `--drafts PATH` selects an explicit file. On first load, drafts from older releases are moved into the shared file and the old file is removed, if the move was written. Older releases used a file keyed on the raw URL, or `tui-drafts.json` in the demo data folder. Files are bound to the same gateway and workspace and written atomically with mode 0600.

Esc keeps a draft, Ctrl+X discards it, and reopening the same composer restores its text, selected source IDs and their local text snapshots, both decision fields, reply target and request ID. Writes run in the background with serialized revisions. Submission waits for its draft to persist, and Ctrl+C flushes the final draft before returning. An unreadable or unwritable draft location prevents submission. A malformed/truncated success response freezes the original payload for an unchanged retry. A send is frozen only when it may have reached the gateway. While the workspace is known to be offline, Enter does not send, and the draft stays editable. A send whose connection was refused, or whose gateway name did not resolve, provably never arrived; it is reported as "nothing was sent" and also stays editable. A draft that was already unconfirmed stays frozen whatever a later attempt reports.

Confirmed save responses immediately select their returned decision, so pressing reply before the next background refresh targets that decision. View navigation remains available while a request is pending. Confirmed chat and reply receipts stay visible across an older in-flight snapshot. Queued archive work is marked saved only after its article appears in a confirmed snapshot. The interface distinguishes an uncertain archive post from a queued one and from a saved article whose room announcement is still pending.

Explicit multiline chat sends up to 12 non-empty IRC lines, each at most 360 bytes. Each line keeps its own request ID. After a partial send, the complete draft remains immutable; retry retrieves confirmed receipts for the earlier lines before continuing. No claim of exactly-once delivery is made when an IRC echo was never received.

Handoff opens a destination/scope review and creates the link only on Enter. Hosted handoff creates a one-use HTTPS phone link; the local demo clearly labels its simulator. An ended handoff retains any open reply draft and prevents another send through that scope.

The terminal’s e action saves an atomic 0600 Markdown export in `exports/` beside its draft file and displays the full path. A failed export leaves any existing file intact. The file contains the decision, original conversation and replies with their article identities.

## Restoring legacy operations

Older outbox rows may contain an identity and payload hash without the full original article. Recovery first retrieves that Message-ID from NNTP and verifies the original hash. If the article is absent, the browser shows **Original article needed** and offers a JSON template containing the known identity fields.

Supply the original title, body, source context and identity. Restoring changed content is rejected without modifying the old row. The original legacy hash is checked before storing the complete payload and resuming normal outbox recovery. No missing summary or context is invented.

```sh
bin/spindle recover --url http://127.0.0.1:7331 \
  --id ORIGINAL_OPERATION_ID --file original-article.json
```

The CLI uses the same authenticated gateway client as the TUI. For hosted access use `SPINDLE_ACCESS_TOKEN` and, if required, `SPINDLE_CA_CERT` with an HTTPS origin. A legacy provider reply additionally requires its original active handoff and matching thread; revoked scope is not restored.

The integration tests cover a confirmed chat/source after 205 later messages and restart, changed-payload rejection, remote confirmation of a legacy article, wrong-original rejection and repeated original restoration producing one article.
