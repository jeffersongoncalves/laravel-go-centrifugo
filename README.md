![Laravel Go Centrifugo](banners/laravel-go-centrifugo.png)

# Laravel Go Centrifugo

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-centrifugo?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-centrifugo/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-centrifugo/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-centrifugo/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-centrifugo?style=flat-square)](LICENSE.md)

[Centrifugo](https://centrifugal.dev) client for [Laravel for Go](https://go.laravel.com):

- broadcast events through the server HTTP API;
- call any other API method (`publish`, `presence`, `history`, `disconnect`...);
- sign HS256 connection and subscription JWTs for the browser client;
- a route that hands the logged-in user their connection token.

Go port of [jeffersongoncalves/laravel-centrifugo](https://github.com/jeffersongoncalves/laravel-centrifugo).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## How it differs from the PHP package

- Laravel for Go's broadcasting config only builds `reverb`, `log` and `discard` connections, so this is a standalone client rather than a `centrifugo` broadcast driver. `*centrifugo.Client` implements `broadcast.Connection`, so a broadcaster you build with `broadcast.New` can publish through it.
- Channel authorization (`/broadcasting/auth` returning subscription tokens) is yours: call `SubscriptionToken` from your own route.
- Failures come back as `error` (`ErrNoSecret`, `*APIError`).

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-centrifugo
```

```go
import centrifugo "github.com/jeffersongoncalves/laravel-go-centrifugo"

laravel.Options{
	Packages: []laravel.Package{centrifugo.New()},
}
```

## Configuration

| Env | Default | Meaning |
|---|---|---|
| `CENTRIFUGO_API_URL` | `http://127.0.0.1:8000/api` | Server HTTP API |
| `CENTRIFUGO_API_KEY` | — | Sent as `X-API-Key` |
| `CENTRIFUGO_TOKEN_HMAC_SECRET` | — | Centrifugo's `token_hmac_secret_key` |
| `CENTRIFUGO_TOKEN_TTL` | `3600` | Token lifetime, seconds |

`TokenRoute` (code, default `broadcasting/centrifugo-token`, `""` = off) serves `{"token": ...}` for the logged-in user, with `sub` = `auth.ID`; a guest gets what `Authenticate` gives.

## Usage

```go
c := centrifugo.From(r)

err := c.Broadcast(r, []string{"orders", "private-orders.42"}, "OrderShipped", map[string]any{"id": 42})
answer, err := c.API(r, "presence", map[string]any{"channel": "chat"})

token, err := c.ConnectionToken(auth.ID(r))
sub, err := c.SubscriptionToken(auth.ID(r), "private-orders.42")

centrifugo.UserID(`App\Models\User`, 7) // "App.Models.User.7", Laravel's format
```

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
