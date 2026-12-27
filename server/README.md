# Lab backend TLS material

`lab-server` is the deterministic backend used only by Vilox Lab. It is not a
product entry point and does not configure devices, system trust, proxies,
routes or the host network.

Each `--addr` listener serves HTTP/1.1 plus HTTP/2 prior knowledge. Harmony's
system HTTP/2 client may use HTTP/1.1 `Upgrade: h2c`, so the same handler is
wrapped with `golang.org/x/net/http2/h2c`. `--tls-cert` and `--tls-key` apply
one external certificate to every ordinary listener; they cannot be combined
with fixture TLS.

## Run history

Use the launch argument `labRun` as `X-Lab-Run` on app requests and as
`run` on control requests. `GET /qa/state?run=<id>` returns that run's
orders, exact method/path counts, successful logins, WebSocket messages,
SSE streams and gRPC calls. `GET /qa/state` returns cumulative counters
since the last global reset, including untagged traffic. Each view retains
its own latest 200 request details. Fault rules and the gRPC Echo reply
counter are server-wide. State lists orders in creation order, while
`GET /qa/orders?run=<id>` and `GET /api/orders` list newest first.

After collecting evidence and stopping that run's traffic, a long-lived
fixture owner can call `DELETE /qa/state?run=<id>`. It removes the run's
details, counters, orders, sequence, accounts, sessions, flaky attempts and
scene submissions. The global counters keep accumulating until
`POST /qa/reset`. A reused ID starts fresh. Scene variants continue to
alternate per client across resets.

`GET /qa/unseen-login/verify?run=<id>` lists submissions in arrival order.
`responseSequence` records the order in which handlers finished with a
status. Verification requires the two expected digests and a 401
`rejected` followed by a 200 `accepted` in that order. An interrupted
submission counts toward the run. The submit route omits the raw query
from request details and records only the expected account and valid digests.

## Fixture TLS

`run.py` starts the backend for its test run. The control listener binds
to `127.0.0.1:8787`. The trusted and intentionally untrusted HTTPS listeners
also bind to loopback. Both use `lab.vilox.test` as the hostname. The trusted
port defaults to `9443`. The untrusted listener uses an ephemeral port.

The backend emits its origins and public CA path after all listeners bind.
`GET /qa/preparation` provides the instance, the browser-facing HTTP
`webOrigin`, the trusted HTTPS `deviceOrigin`, and the intentionally
untrusted HTTPS origin. [Register the dedicated source workspace](../README.md#register-this-lab-directory)
with the `lab.vilox.test` mapping to `127.0.0.1`, that capture host and the
persistent CA path. The runner checks these settings and the backend's
readiness record on each invocation. The host control requests use
the control listener directly. Device App traffic goes through its system
proxy to Vilox.

The backend also owns and serves the hybrid WebView fixture. `GET /web/hybrid`
returns the embedded document, `GET /web/lab-poster.png` and
`GET /web/lab-clip.mp4` return its media, and `GET /web/frame` returns the
iframe document. `/qa/preparation` returns `webOrigin` from the dynamically
bound HTTP listener and the trusted HTTPS `deviceOrigin`. Native Lab requests
continue to use `deviceOrigin`. Only explicit cross-origin acceptance cases
pass `webOrigin` as the WebView parent and keep `deviceOrigin` for the iframe.
The iframe targets `webOrigin` with `postMessage`, allowing the Lab case to
verify the browser-reported child origin without changing the frame URL.

The material directory contains `authority.pem` (the CA and its private key,
owner-only) and `ca.pem` (the public CA used by Engine for upstream validation).
The backend reuses this CA on restart, issues the server leaf in memory, and
uses a separate self-signed leaf for the TLS rejection case. Devices only
need the existing Vilox capture CA.

Local checks without a device or shared backend:

```sh
go -C server test ./...
python3 app/ios/tests/check-grpc.py
```

For author checks with the packaged Worker, see [Lab checks](../README.md#checks).
