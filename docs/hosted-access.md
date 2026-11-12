# Hosted owner and phone access

Local `demo` remains loopback-only. To expose a gateway, use `serve` with an explicit HTTPS origin, a certificate matching that origin, and a private owner token. TLS terminates in Spindle; forwarded headers are not trusted.

```sh
# Generate and save a random token privately, then load it into this shell.
# Do not commit tokens or pass them as command-line arguments.
export SPINDLE_OWNER_TOKEN="$(openssl rand -hex 32)"
./spindle serve --addr 0.0.0.0:7331 \
  --public-url https://spindle.example:7331 \
  --tls-cert /private/fullchain.pem --tls-key /private/key.pem \
  --irc ircs://irc.example:6697 --nntp nntps://news.example:563 \
  --nick yourname --data /private/spindle
```

Open `/app` and enter the owner token on the sign-in page. Owner cookies expire after 12 hours and are Secure, HttpOnly and SameSite=Strict. Requests check the configured Host, actual TLS connection, Origin, same-origin client header, and a per-session CSRF token. Session hashes are saved atomically in a private file. Sign out revokes that session; rotating the owner token and restarting revokes all prior sessions and unused pairing links. Open event streams revalidate before every event and at each 15-second heartbeat.

Choose a decision and **Continue on phone**. The generated link is valid for ten minutes and can be exchanged once for a four-hour device session. The credential stays in the URL fragment until the phone removes it and submits the exchange. The phone can read, reply to, or end only that handoff; it cannot read the workspace, other threads, exports or event stream. **End this handoff** revokes current access and unopened links. Use a hostname and certificate the phone trusts and can reach. This is one workspace owner with scoped devices, not multi-user account administration.

Terminal and scripting clients use `SPINDLE_ACCESS_TOKEN` with the owner's token and `--url https://spindle.example:7331`. For a private CA set `SPINDLE_CA_CERT=/private/ca.pem`. These clients reject plaintext token transport, verify certificates, and never forward credentials through redirects or to another origin. Browser credentials are never saved in browser storage; unsent drafts remain tab-local after sign-out.

Verification: Go TLS/API tests exercise anonymous denial, cross-origin/CSRF rejection, one-use pairing, cross-thread denial, live revocation, rate limits, restart and token rotation. The hosted Playwright fixture runs isolated real IRC/NNTP servers behind HTTPS and uses a separate phone browser context. Normal tests never require production credentials.
