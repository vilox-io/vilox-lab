Lab gRPC uses Apple's NIO HTTP/2 and NIOTransportServices over Network.framework.
The official libraries own HTTP/2 framing, HPACK, stream state and flow control.
This package implements the Lab Echo unary envelope/protobuf fields and collects
all final metadata, including repeated fields and binary metadata. Missing final
status, truncated transport or malformed unary payloads fail explicitly.

HTTPS advertises `h2` and uses only Network.framework's system trust. The Lab
App has no fixture anchor, certificate pin, private CA or custom TLS
validation; a capture CA must be installed in the device's user trust store by
the tester. HTTP endpoints use HTTP/2 prior knowledge; preparation must supply
a matching gRPC endpoint. Each RPC owns one connection with a ten-second
deadline and closes it on cancellation. REST, SSE and WebSocket calls remain in
the app's URLSession client and likewise use default system trust.

The exact Apple transport versions are in `Package.swift`. `Package.resolved`
also pins every transitive dependency. The same pins are tracked at Xcode's
standard workspace lock path; when intentionally updating dependencies, resolve
this package and copy its lock to
`../ViloxLab.xcodeproj/project.xcworkspace/xcshareddata/swiftpm/Package.resolved`.
`../tests/check-grpc.py` checks that the locks agree and forbids implicit updates.
`xcodegen generate` preserves the workspace lock; the rest of the generated
project remains ignored.

From the repository root, run:

```sh
python3 app/ios/tests/check-grpc.py
```

This requires macOS, Swift and Node.js. It starts ephemeral loopback HTTP/2
peers and runs the production client through normal/nonzero/trailers-only and
reset-stream responses, missing status, malformed messages, large Unicode
messages, cancellation, and actual system rejection of an untrusted TLS peer.
For a DATA response, the NIO checks read the final HEADERS for the RPC status
and metadata. The separate `../tests/check-urlsession-trailers.py` experiment
checks HTTP 200 for normal and nonzero replies, the initial status for
trailers-only, and a transport error for a reset stream.

The cancellation XCTest accepts any thrown error. To verify cancellation and
peer shutdown together, send a unique `x-lab-probe-id` on `/hold`. After its
startup line the peer emits JSON events with `probe` and `streamId`. Wait for
`held`, cancel the task, and require both Swift's `CancellationError` and
`closed` for the same pair before stopping the client or peer. An earlier
transport failure keeps its original error.

The TLS peer's temporary certificate is never anchored in the production
client; a successful captured HTTPS path is device acceptance with a capture CA
installed as a user certificate, not a macOS unit-test fixture.

Generate the app with `xcodegen generate` in `app/ios`, then build with
`-onlyUsePackageVersionsFromResolvedFile`. Both the app and this package retain
an iOS 16 deployment target; building with a newer SDK does not prove execution
on iOS 16.
