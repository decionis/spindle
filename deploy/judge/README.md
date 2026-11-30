# Judge-accessible deployment

This runs one Spindle gateway on a public HTTPS name, backed by independent Ergo (IRC) and INN2 (NNTP) servers on a private Docker network. Judges sign in with an owner token you send them privately. Nothing is reachable without that token except the website, the sign-in page and `/api/health`.

## What you need

- A Linux host with Docker Compose v2, ports 80 and 443 open, and a DNS name pointing at it, for example `judge.example.com`.
- A certificate for that name. With certbot: `sudo certbot certonly --standalone -d judge.example.com`.

Hosting costs money and runs on an account you control. Choose the provider yourself. These steps assume nothing provider-specific. For an Azure VM deployed from GitHub Actions (Bicep, images from ghcr.io, backups, migrations), see [deploy/azure/README.md](../azure/README.md).

## Steps

```sh
git clone https://github.com/decionis/spindle && cd spindle/deploy/judge
sudo ./setup.sh judge.example.com /etc/letsencrypt/live/judge.example.com
docker compose up -d --build
./smoke.sh
```

`setup.sh` writes `.env` (mode 600) with a random 64-character owner token and NNTP password. It also creates a private CA for the internal IRC and NNTP links, and copies the public certificate. It never overwrites an existing `.env` or CA. `smoke.sh` checks that anonymous requests are refused, then signs in, waits for IRC and NNTP, sends one message and saves one decision. It prints `PASS` at the end.

`smoke-share.sh` checks one live terminal share with two viewers through the same hosted gateway. The owner creates a share and two one-use links. Both viewers watch and see a marker line in a rendered frame. A reused link is refused as already used, and a third link still works. A viewer cannot post output or read `/api/state`. Stopping with the reason "exited" ends both streams with "The command exited." within 2 seconds, and nothing is recorded. It takes an optional env file path (`./smoke-share.sh /path/to/env`) and `SMOKE_CACERT`, and prints `PASS` at the end. The gateway allows 10 link exchanges per minute per address, and one run uses 5.

## What to give judges

- The URL: `https://judge.example.com/app`.
- The owner token from `.env` (`SPINDLE_OWNER_TOKEN`). Send it through the private judging-instructions field, not in the public README or video.
- A note: "The room starts empty. Type two or three messages, select them, and press Resurrect. The decision is posted to a real INN2 server."

## Risks and limits

- Every judge shares one owner session type. Anyone with the token can read and post in this demo workspace. Put no real conversations in it.
- After judging, rotate the token. Edit `SPINDLE_OWNER_TOKEN` in `.env` and run `docker compose up -d`. A restart with a new token ends all old sessions and unused phone links.
- Renew the public certificate before it expires, re-run `setup.sh` to copy it, and restart. The internal CA lasts 120 days.
- Telegram is off. To show the phone handoff, use **Continue on phone** in a second browser. That uses Spindle's own one-use device link.
- The INN2 archive lives inside its container. Recreating that container (for example `docker compose down` then `up`) empties the server archive. Spindle keeps its confirmed copy in the `spindle-data` volume and shows it, but new readers see only what is posted afterwards. `docker compose down --volumes` also deletes Spindle's copy.

## Verification status

The `judge-stack` job in `.github/workflows/packaging.yml` runs these same steps on a GitHub runner with a throwaway `localhost` certificate. It passed on PR #21: anonymous access refused, owner sign-in, IRC and NNTP online, one decision saved in INN2. The Azure deployment serves the [hosted workspace](https://spindle.decionis.com/app). A signed-out visitor sees the token form. The [deployment record](../azure/README.md#validation) documents an authenticated smoke test against Ergo and INN2.
