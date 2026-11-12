# Telegram continuation

Enable the bridge deliberately. Create a bot through the official BotFather flow and save its token outside the repository in a private file:

```text
SPINDLE_TELEGRAM_TOKEN=your-bot-token
SPINDLE_TELEGRAM_BOT=YourBotUsername
```

Set the file to mode 0600. Start `spindle demo --telegram-config /private/telegram.env` for fictional loopback data, or pass the same flag to a configured `serve` gateway. Alternatively `--telegram` reads those two environment variables. No token is passed in process arguments, exposed by the API, or included in transport errors. The gateway verifies the bot identity with getMe. It uses long polling only; remove an existing webhook through Telegram's documented administration flow before enabling polling. Only one gateway should poll a bot.

Open **Telegram → Pair my Telegram account**. Spindle shows **Waiting for Telegram** and a server-derived expiry countdown. Open the ten-minute link in Telegram and press Start. It then shows **Awaiting your confirmation**; an expired code requires a fresh one-use link. Return to Spindle, verify the displayed exact user/private-chat identity and choose **Confirm this destination**. No content is sent by pairing alone. Open a decision, choose **Send to Telegram**, inspect the named destination and exact summary preview, then send it. Sources remain in the archive. In Telegram, reply to that bot message; an ordinary unthreaded message does not select an implicit target.

Each provider message receipt stores its bot/account/chat/handoff/root identity. Incoming updates and the next polling cursor commit together in the workspace SQLite journal before Telegram is acknowledged. The saved update is processed with a stable bot/update operation ID, so a crash or replay does not duplicate an NNTP reply. Replies preserve References and enqueue a separately tracked IRC announcement with `telegram` attribution.

A lost sendMessage response is **Delivery uncertain**, because Telegram provides no idempotency key or sent-message lookup for this call. It is never automatically resent. Check the bot chat and explicitly accept a possible duplicate before retrying. A provider rate limit persists its retry time; known request failures explicitly show **Delivery failed** with a retry action. Ending a handoff or disconnecting the account prevents later delivery/replies through it. Copies already delivered to Telegram may remain there.

Automated verification uses a local fake Bot API with real workspace IRC/NNTP servers. It covers owner confirmation, two-thread routing, wrong chats, repeated updates, restart between receipt and processing, journal failure, rate limits, lost send acknowledgement and revocation. Production credentials are never used by the normal suite.

## Observed live test — 12 November 2026

The user-authorized new bot is [SpindleBot, @SpindleWorkspaceBot](https://t.me/SpindleWorkspaceBot). The shorter username was unavailable. Its token was stored only in the owner's private local configuration. In the actual browser UI, the owner account was paired and confirmed, a fictional decision was previewed and sent, and its receipt was observed in Telegram Desktop. A reply to that exact provider message produced one NNTP reply with the original root in References and one attributed IRC announcement. The browser then ended the handoff and displayed revoked. No physical-phone or mobile operating-system claim is made from this Desktop test.

The local live-test archive remains at `/tmp/spindle-telegram-live-20261112`; temporary data can disappear after a reboot. Copy it to a chosen private data directory before relying on it long term.

A physical-phone observation is still unrecorded. Use the [evidence collection checklist](evidence/README.md#physical-phone-telegram-round-trip) to capture the actual device, receipt, reply, restart and revocation results.
