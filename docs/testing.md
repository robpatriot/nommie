# Testing

Run everything through `scripts/test`. `scripts/test --help` lists the scopes.

Tiers:
- Unit: no network, database or filesystem. Runs in seconds. The default.
- Integration: uses a real database or services.
- End to end: the whole app driven through the browser.
