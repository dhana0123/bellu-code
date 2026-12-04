import { UnknownError } from "@bellucode/protocol/errors"
import { Effect } from "effect"
import { HttpApiBuilder } from "effect/http-api"
import { Api } from "../api"

// The Go server owns /api/experimental/cve/*; the gateway routes those requests to it before they
// reach this server. HttpApiBuilder requires a handler for every endpoint, so these stubs exist for
// typing only and are not reached in production.
const notServed = () => Effect.fail(new UnknownError({ message: "CVE routes are served by the Go server" }))

export const ExperimentalCveHandler = HttpApiBuilder.group(Api, "server.cve", (handlers) =>
  handlers
    .handle("lookup", notServed)
    .handle("graph", notServed)
    .handle("status", notServed)
    .handle("setMode", notServed)
    .handle("registerKey", notServed)
    .handle("removeKey", notServed)
    .handle("get", notServed),
)
