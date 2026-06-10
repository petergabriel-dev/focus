# 02 Codex OAuth Auth

## Purpose and scope

Focus v1 will authenticate to the Codex subscription backend with the same ChatGPT-subscription OAuth/PKCE shape used by Pi, rather than a pay-per-token API key. API-key fallback will remain deferred. This decision follows the captured Pi context that v1 targets Codex OAuth/PKCE, reuses the Codex OAuth client/originator, and accepts that this path is unofficial and may break (Captured Pi notes 7-13, 25).

The design source for this document is Pi `@earendil-works/pi-ai` version `0.78.1` (`../pi/packages/ai/package.json`) and the OAuth implementation cited below.

## Auth boundary / package responsibilities

`internal/auth` will own:

- starting the browser PKCE login flow for provider `openai-codex`, whose Pi provider ID and display name are `openai-codex` and `ChatGPT Plus/Pro (Codex Subscription)` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:563-605`);
- managing the localhost callback server when the provider uses a callback server (`../pi/packages/ai/src/utils/oauth/types.ts:43-72`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:563-605`);
- exchanging authorization codes and refreshing tokens at `https://auth.openai.com/oauth/token` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:154-192`);
- extracting `accountId` from the protocol-level JWT claim `https://api.openai.com/auth` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:64-67`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:400-418`);
- persisting Focus credentials at `~/.config/focus/credentials.json`, as proposed in `docs/design/01-architecture.md`.

The package should expose a small credential contract to the rest of Focus. Callers should not know whether credentials came from browser login, optional device-code login, or refresh.

## Browser PKCE flow

Browser login will be the primary/default login path. Pi exposes both browser and device login methods, with browser/default and device choices on the provider (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:569-574`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:563-605`).

### Constants

Focus will use these OAuth constants from the Codex context:

| Item | Value | Evidence |
| --- | --- | --- |
| OAuth base URL | `https://auth.openai.com` | `../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44` |
| authorize endpoint | `https://auth.openai.com/oauth/authorize` | `../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44` |
| token endpoint | `https://auth.openai.com/oauth/token` | `../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44` |
| client ID | `app_EMoamEEZ73f0CkXaXp7hrann` | `../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44` |
| redirect URI | `http://localhost:1455/auth/callback` | `../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44` |
| scope | `openid profile email offline_access` | `../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44` |
| JWT claim path | `https://api.openai.com/auth` | `../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44` |

### PKCE and state

Focus will generate a PKCE verifier from 32 random bytes and derive the S256 challenge by SHA-256 hashing the verifier and base64url encoding the digest, matching Pi's PKCE helper (`../pi/packages/ai/src/utils/oauth/pkce.ts:21-33`). It will generate OAuth `state` from 16 random bytes encoded as hex (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:71-76`).

The browser authorize URL will be built with these query parameters, all sourced from Pi's `createAuthorizationFlow` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:297-315`):

| OAuth parameter | Focus value |
| --- | --- |
| `response_type` | `code` |
| `client_id` | `app_EMoamEEZ73f0CkXaXp7hrann` |
| `redirect_uri` | `http://localhost:1455/auth/callback` |
| `scope` | `openid profile email offline_access` |
| `code_challenge` | SHA-256/base64url PKCE challenge |
| `code_challenge_method` | `S256` |
| `state` | random state value |
| `id_token_add_organizations` | `true` |
| `codex_cli_simplified_flow` | `true` |
| `originator` | default `pi` |

### Local callback

Focus will listen on port `1455` and handle `GET /auth/callback` on localhost (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:339-364`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:372-381`). Pi defaults the callback host to `127.0.0.1` unless `PI_OAUTH_CALLBACK_HOST` overrides it, while the registered redirect URI remains `http://localhost:1455/auth/callback` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:49-51`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44`).

On callback, Focus will:

1. read query parameters `state` and `code` from `/auth/callback`;
2. reject the callback if `state` does not match the generated value;
3. reject the callback if `code` is missing;
4. return a short success page when accepted.

These protocol checks mirror Pi's local server route, state validation, required code handling, and success page (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:339-364`). The broader browser login orchestration will start the auth flow, start the local server, support a manual paste fallback if needed, and exchange the resulting code with the registered redirect URI (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:471-550`).

## Token exchange and refresh

### Authorization-code exchange

Focus will exchange the authorization code with an HTTP `POST` to `https://auth.openai.com/oauth/token` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:154-173`). The request header will be:

| Header | Value | Evidence |
| --- | --- | --- |
| `Content-Type` | `application/x-www-form-urlencoded` | `../pi/packages/ai/src/utils/oauth/openai-codex.ts:154-173` |

The form body will include these OAuth parameters (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:154-173`):

| Parameter | Value |
| --- | --- |
| `grant_type` | `authorization_code` |
| `client_id` | `app_EMoamEEZ73f0CkXaXp7hrann` |
| `code` | callback authorization code |
| `code_verifier` | original PKCE verifier |
| `redirect_uri` | `http://localhost:1455/auth/callback` |

Pi reads token response fields `access_token`, `refresh_token`, and `expires_in`, then converts them to `{ access, refresh, expires }` where `expires = Date.now() + expires_in * 1000` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:131-151`). Pi's token shape is `access`, `refresh`, and `expires` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:46-47`; `../pi/packages/ai/src/utils/oauth/types.ts:3-8`).

### Refresh

Focus will refresh tokens before use when stored credentials are expired. Pi's OAuth index refreshes when `Date.now() >= creds.expires`, then returns the provider API key (`../pi/packages/ai/src/utils/oauth/index.ts:135-160`). The Codex provider returns refreshed credentials and exposes `credentials.access` as the API key (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:556-605`).

Refresh will use an HTTP `POST` to `https://auth.openai.com/oauth/token` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:176-192`). The request header will be:

| Header | Value | Evidence |
| --- | --- | --- |
| `Content-Type` | `application/x-www-form-urlencoded` | `../pi/packages/ai/src/utils/oauth/openai-codex.ts:176-192` |

The refresh form body will include these OAuth parameters (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:176-192`):

| Parameter | Value |
| --- | --- |
| `grant_type` | `refresh_token` |
| `refresh_token` | stored refresh token |
| `client_id` | `app_EMoamEEZ73f0CkXaXp7hrann` |

The refresh response will be normalized with the same `access_token`, `refresh_token`, and `expires_in` handling used for the initial exchange (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:131-151`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:176-192`).

## Credentials and storage

Focus will store a single Codex OAuth credential file at `~/.config/focus/credentials.json`. The file should be mode-restricted by the implementation, but this design leaves exact permissions and keychain integration deferred.

Credential shape will be:

```json
{
  "access": "oauth-access-token",
  "refresh": "oauth-refresh-token",
  "expires": 1730000000000,
  "accountId": "chatgpt-account-id"
}
```

The `access`, `refresh`, and `expires` fields come from Pi's OAuth credential shape (`../pi/packages/ai/src/utils/oauth/types.ts:3-8`) and token conversion (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:46-47`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:131-151`). The final Codex credentials returned by Pi include `accountId` in addition to `access`, `refresh`, and `expires` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:400-418`).

## Account ID extraction

After token exchange or refresh, Focus will extract the account ID from the access token JWT. Pi decodes the JWT payload by splitting the token, decoding the payload segment, and JSON parsing it (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:108-117`). The protocol-level claim path is `https://api.openai.com/auth` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44`). That claim contains `chatgpt_account_id` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:64-67`). Pi extracts this claim and returns credentials with `accountId` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:400-418`).

Conceptually:

```text
payload = decode JWT payload segment
claim = payload["https://api.openai.com/auth"]
accountId = claim["chatgpt_account_id"]
credentials = { access, refresh, expires, accountId }
```

Focus should treat a missing or malformed claim as an auth failure rather than silently storing credentials without an account ID.

## Go stdlib mapping

The implementation should use Go standard library packages for this auth layer:

| Need | Go stdlib package |
| --- | --- |
| local callback server, authorize redirect, token POSTs | `net/http` |
| secure verifier/state bytes | `crypto/rand` |
| PKCE S256 challenge | `crypto/sha256` |
| base64url encoding/decoding for PKCE and JWT payload | `encoding/base64` with raw URL encoding |
| JSON token responses, credential file, JWT claim parsing | `encoding/json` |
| expiry math and comparisons | `time` |
| cancellation/timeouts for local server, token calls, optional device polling | `context` |

This maps directly to Pi's observed protocol behavior: random PKCE/state generation (`../pi/packages/ai/src/utils/oauth/pkce.ts:21-33`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:71-76`), HTTP callback and token requests (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:339-381`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:154-192`), JSON token and JWT handling (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:108-151`), and expiry/refresh decisions (`../pi/packages/ai/src/utils/oauth/index.ts:135-160`).

## Optional device-code flow

Device-code login should be secondary/headless optional, not the default. Pi exposes browser and device choices on the provider, with browser/default login as the primary path (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:569-574`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:563-605`).

If implemented, Focus will request a user code with an HTTP `POST` to `https://auth.openai.com/api/accounts/deviceauth/usercode` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44`, `../pi/packages/ai/src/utils/oauth/openai-codex.ts:195-237`). The request header will be `Content-Type: application/json`, and the JSON request body will contain `client_id` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:195-237`). The response fields will include `device_auth_id`, `user_code`, and `interval` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:195-237`). Pi also defines `DEVICE_VERIFICATION_URI` as `/codex/device`, `DEVICE_REDIRECT_URI` as `/deviceauth/callback`, and a device timeout of `15 * 60` seconds (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44`).

Focus would then show the user code and verification URI and poll `https://auth.openai.com/api/accounts/deviceauth/token` with HTTP `POST`, header `Content-Type: application/json`, and JSON fields `device_auth_id` and `user_code` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:239-295`). Pi treats `403`/`404`, `deviceauth_authorization_pending`, and `slow_down` as pending/pace-control conditions, and success returns `authorization_code` and `code_verifier` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:239-295`). Pi emits `userCode`, `verificationUri`, `intervalSeconds`, and `expiresInSeconds`, then exchanges `authorizationCode` and `codeVerifier` with `DEVICE_REDIRECT_URI` (`../pi/packages/ai/src/utils/oauth/openai-codex.ts:433-450`). Pi's generic device-code helper describes polling intervals, `slow_down` increments, timeout, and cancellation behavior (`../pi/packages/ai/src/utils/oauth/device-code.ts:40-80`).

## Risk note

Reusing the Codex `CLIENT_ID`, `originator`, and `auth.openai.com` flow is unofficial. It may violate or fall outside stable public API expectations, it can break without notice, and it may be sensitive to OpenAI Terms of Service or account policy changes. Focus v1 accepts this risk only because the project goal is compatibility with the ChatGPT-subscription Codex path rather than pay-per-token API keys (Captured Pi notes 7-13, 25). The implementation should keep this auth boundary isolated so future replacement with an official API-key or supported OAuth path remains possible.

## Evidence Footer

- `../pi/packages/ai/package.json` — Pi package version evidence: `@earendil-works/pi-ai` version `0.78.1`.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:31-44` — Codex constants: client ID, auth/token/device endpoints, redirect URIs, scope, JWT claim path, login method constants, timeout.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:46-47` — token shape `access`, `refresh`, `expires`.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:49-51` — callback host default/override.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:64-67` — JWT claim contains `chatgpt_account_id`.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:71-76` — random state generation.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:108-117` — JWT payload decode.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:131-151` — token response fields and expiry conversion.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:154-173` — authorization-code token request endpoint, header, and form parameters.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:176-192` — refresh token request endpoint, header, and form parameters.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:195-237` — device user-code request endpoint, header, request body, and response fields.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:239-295` — device token polling endpoint, header, request body, pending handling, and success fields.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:297-315` — browser authorization URL parameters.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:339-364` — callback route, state/code checks, success response.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:372-381` — local callback server listens on port `1455`.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:400-418` — account ID extraction and final credential shape.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:433-450` — device flow emitted fields and exchange with device redirect URI.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:471-550` — browser login orchestration, callback server, manual paste fallback, exchange with redirect URI.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:556-605` — provider refresh/getApiKey implementation and provider contract values.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:563-605` — provider ID/name, callback server use, browser/device methods.
- `../pi/packages/ai/src/utils/oauth/openai-codex.ts:569-574` — browser login default and device-code secondary option.
- `../pi/packages/ai/src/utils/oauth/pkce.ts:21-33` — PKCE verifier and S256 challenge generation.
- `../pi/packages/ai/src/utils/oauth/types.ts:3-8` — OAuth credential base shape.
- `../pi/packages/ai/src/utils/oauth/types.ts:43-72` — provider callbacks and interface contract.
- `../pi/packages/ai/src/utils/oauth/index.ts:135-160` — refresh-on-expiry and API-key return behavior.
- `../pi/packages/ai/src/utils/oauth/device-code.ts:40-80` — polling intervals, slow-down, timeout, and cancellation behavior.
- Captured Pi notes 7-13, 25 — v1 uses ChatGPT-subscription Codex OAuth/PKCE, reuses Codex client/originator and `auth.openai.com`, accepts unofficial breakage/ToS risk, and defers API-key fallback.

## Open Questions / Deferred

- API-key fallback remains deferred for v1.
- WebSocket transport remains deferred outside this auth design.
- Exact credential-file permissions, OS keychain integration, and multi-account credential selection are deferred.
- Device-code login is optional/secondary and may be implemented after browser login.
- The long-term answer for official OAuth/client registration remains unresolved because the current Codex flow is unofficial and breakage-prone.
