# Authenticated IRC and NNTP

`serve` supports IRCv3 SASL PLAIN and NNTP AUTHINFO USER/PASS. Password authentication requires `ircs://` / `nntps://`, even on loopback. Supply passwords through `SPINDLE_IRC_PASSWORD` and `SPINDLE_NNTP_PASSWORD`; endpoints and protocol traces never include them.

```sh
bin/spindle serve --data .spindle-team --workspace-id team-dev \
  --nick alice --irc ircs://irc.example.org:6697 --irc-user alice \
  --nntp nntps://news.example.org:563 --nntp-user alice
```

Use `--ca-cert /path/to/private-ca.pem` to add a private CA to system trust. There is no option to disable certificate chain, hostname or expiry verification. Plaintext remains available for the numeric-loopback fixtures when no credentials are configured. The HTTP gateway remains local until explicitly configured for hosted sessions in the next PR.

IRC must offer message-tags and echo-message, and SASL PLAIN when credentials are supplied. CAP LS continuation lines and optional server-time are handled; registration waits for successful authentication. NNTP accepts posting and read-only greetings, refreshes capabilities after authentication, and switches reader mode when requested by the server.

Run `bash scripts/test-interop.sh` with Docker and OpenSSL installed. It creates isolated Ergo v2.19.1 and Debian INN2 servers, temporary test certificates, a new IRC account and an authenticated NNTP reader. Published ports bind only to loopback. The test verifies SASL, server message IDs, MIME posting, reply References and a separate NNTP reader, then removes its containers and generated credentials. The fixed NNTP password exists only inside this disposable test stack; it is not a deployment credential.

The normal Go suite also checks certificate rejection, authentication failure, secret redaction, multiline capability negotiation and the 400-byte SASL chunk boundary.

Observed on 12 November 2026: Ergo v2.19.1 and INN2 2.7.1 pass the independent round trip on Docker Desktop (arm64). INN2 exposed an invalid empty initial source-ID header line; the serializer now puts the first value on that line and folds only subsequent values.
