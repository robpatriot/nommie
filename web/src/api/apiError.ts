import { Code, ConnectError } from "@connectrpc/connect";
import { ErrorCode, ErrorDetailSchema } from "../gen/nommie/v1/error_pb";

/** A code the server sends, by the name the generated enum gives it. */
export type ServerErrorCode = Exclude<keyof typeof ErrorCode, "UNSPECIFIED">;

/**
 * Codes the browser gives to failures that carry none of the server's:
 * the network failed, or something answered that was not this server's code.
 */
export const CLIENT_ERROR_CODES = ["NETWORK_ERROR", "UNKNOWN"] as const;
export type ClientErrorCode = (typeof CLIENT_ERROR_CODES)[number];

export type ApiErrorCode = ServerErrorCode | ClientErrorCode;

/** Every code a failure can have, the server's and the browser's. */
export const ERROR_CODES: readonly ApiErrorCode[] = [
  ...Object.keys(ErrorCode).filter(
    (key): key is ServerErrorCode =>
      Number.isNaN(Number(key)) && key !== "UNSPECIFIED",
  ),
  ...CLIENT_ERROR_CODES,
];

/**
 * Whether a failure is one the API's client reports to the app, which
 * reacts to it once for every call: nobody is signed in, or the page is too
 * old to be served. A call or stream that fails so is not retried.
 */
export function reportedToApp(error: ApiError): boolean {
  return error.code === "UNAUTHENTICATED" || error.code === "CLIENT_TOO_OLD";
}

/**
 * The one shape of every failure of a call to the server: the code, the
 * parameters its message needs, and the trace id under which the server
 * logged it. The message a person reads is built from the code and the
 * parameters in their language; the server sends no text.
 */
export class ApiError extends Error {
  readonly code: ApiErrorCode;
  readonly params: Readonly<Record<string, string>>;
  readonly traceId: string;

  constructor(
    code: ApiErrorCode,
    params: Readonly<Record<string, string>>,
    traceId: string,
    options?: ErrorOptions,
  ) {
    super(code, options);
    this.name = "ApiError";
    this.code = code;
    this.params = params;
    this.traceId = traceId;
  }
}

/**
 * Converts whatever a call threw into an ApiError. `traceId` is the id the
 * call was sent with: the server adopts it, so it names the call in the logs
 * even when the failure carries no id of its own.
 */
export function toApiError(reason: unknown, traceId: string): ApiError {
  if (reason instanceof ApiError) {
    return reason;
  }
  const error = ConnectError.from(reason);
  const detail = error.findDetails(ErrorDetailSchema)[0];
  if (detail) {
    return new ApiError(
      serverCode(detail.code) ?? "UNKNOWN",
      { ...detail.params },
      detail.traceId || traceId,
      { cause: error },
    );
  }
  return new ApiError(codeWithoutDetail(error), {}, traceId, { cause: error });
}

function serverCode(code: ErrorCode): ServerErrorCode | undefined {
  // A number this page's definitions lack comes from a newer server.
  const name = ErrorCode[code] as keyof typeof ErrorCode | undefined;
  return name === undefined || name === "UNSPECIFIED" ? undefined : name;
}

/**
 * A failure the server's code did not write: a refusal by Connect itself, a
 * proxy answering while no server is up, or a network that failed. It is
 * known by its Connect code alone. "Unauthenticated" is never inferred here:
 * only the server's own code signs a person out, and a proxy may answer 401.
 */
function codeWithoutDetail(error: ConnectError): ApiErrorCode {
  switch (error.code) {
    case Code.Unavailable:
      return "SERVICE_UNAVAILABLE";
    case Code.DeadlineExceeded:
      return "TIMEOUT";
    case Code.Unknown:
      // fetch rejects with a TypeError when no response arrived, and when it
      // refused the one that did, such as a redirect.
      return error.cause instanceof TypeError ? "NETWORK_ERROR" : "UNKNOWN";
    default:
      return "UNKNOWN";
  }
}
