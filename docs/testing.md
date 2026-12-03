# Testing

Run everything through `scripts/test`. `scripts/test --help` lists the scopes.

## Tiers
- Unit: no network, database or filesystem. Runs in seconds. The default.
- Integration: uses a real database or services.
- End to end: the whole app driven through the browser.

## Writing tests
- Tests are deterministic. Never wait on real time: no sleeps or delays.
  Control when asynchronous work progresses.
- Assert on structure (types, codes, fields), not on message strings.
- Cover complex logic, edge cases and error paths.
- When behaviour changes, add or update the tests in the same change.
