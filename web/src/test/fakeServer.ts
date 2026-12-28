import { create } from "@bufbuild/protobuf";
import {
  Code,
  ConnectError,
  createRouterTransport,
  type Interceptor,
  type ServiceImpl,
  type Transport,
} from "@connectrpc/connect";
import { BUILD_HEADER } from "../api/build";
import { COMPATIBILITY_HEADER } from "../api/compatibility";
import { TRACE_ID_HEADER } from "../api/traceId";
import { AdminService } from "../gen/nommie/v1/admin_pb";
import { ErrorCode, ErrorDetailSchema } from "../gen/nommie/v1/error_pb";
import { GameService } from "../gen/nommie/v1/game_service_pb";
import { LobbyService } from "../gen/nommie/v1/lobby_pb";
import { StatsService } from "../gen/nommie/v1/stats_pb";
import {
  ColourScheme,
  Locale,
  SettingsSchema,
  UserSchema,
  UserService,
  type Settings,
  type User,
} from "../gen/nommie/v1/user_pb";

/**
 * The fake server's answers: handlers of the generated services, written by
 * each test. A method with no handler answers "unimplemented".
 */
export interface FakeHandlers {
  readonly user?: Partial<ServiceImpl<typeof UserService>>;
  readonly game?: Partial<ServiceImpl<typeof GameService>>;
  readonly lobby?: Partial<ServiceImpl<typeof LobbyService>>;
  readonly admin?: Partial<ServiceImpl<typeof AdminService>>;
  readonly stats?: Partial<ServiceImpl<typeof StatsService>>;
}

/** A call as the server received it. */
export interface ReceivedCall {
  /** `<package>.<Service>/<Method>`, such as `nommie.v1.UserService/GetMe`. */
  readonly procedure: string;
  readonly traceId: string | null;
  /** The value of the compatibility number's header, as it was sent. */
  readonly compatibility: string | null;
  /** The value of the build id's header, as it was sent. */
  readonly build: string | null;
  /** The request message of a unary call; a stream's is not kept. */
  readonly message: unknown;
}

export interface FakeServer {
  /** The transport to hand the app in place of the network's. */
  readonly transport: Transport;
  /** Every call the server received, oldest first. */
  readonly received: readonly ReceivedCall[];
  /**
   * While true, no call reaches the server: each fails as the browser's
   * fetch does when no answer arrives at all, and none is in `received`.
   */
  offline: boolean;
  /**
   * Fails every stream now open as a dropped network does: with no answer
   * from the server. Combine it with `offline` for an outage.
   */
  readonly dropStreams: () => void;
}

/**
 * A server for tests that speaks the real protocol, over Connect's
 * in-memory transport: the app's own client encodes every request and
 * decodes every answer and error, as it does over the network.
 */
export function createFakeServer(handlers: FakeHandlers = {}): FakeServer {
  const received: ReceivedCall[] = [];

  const record: Interceptor = (next) => (request) => {
    received.push({
      procedure: `${request.service.typeName}/${request.method.name}`,
      traceId: request.header.get(TRACE_ID_HEADER),
      compatibility: request.header.get(COMPATIBILITY_HEADER),
      build: request.header.get(BUILD_HEADER),
      message: request.stream ? undefined : request.message,
    });
    return next(request);
  };

  const inMemory = createRouterTransport(
    (router) => {
      router.service(UserService, handlers.user ?? {});
      router.service(GameService, handlers.game ?? {});
      router.service(LobbyService, handlers.lobby ?? {});
      router.service(AdminService, handlers.admin ?? {});
      router.service(StatsService, handlers.stats ?? {});
    },
    { router: { interceptors: [record] } },
  );

  const drops = new Set<(reason: unknown) => void>();

  const server: FakeServer = {
    received,
    offline: false,
    transport: {
      unary(...args) {
        return server.offline ? noAnswer() : inMemory.unary(...args);
      },
      async stream(...args) {
        if (server.offline) {
          return noAnswer();
        }
        const response = await inMemory.stream(...args);
        return { ...response, message: droppable(response.message, drops) };
      },
    },
    dropStreams() {
      for (const drop of [...drops]) {
        drop(networkFailure());
      }
    },
  };
  return server;
}

function networkFailure(): ConnectError {
  return ConnectError.from(new TypeError("Failed to fetch"));
}

function noAnswer(): Promise<never> {
  return Promise.reject(networkFailure());
}

/** A stream's messages, cut off when `dropStreams` is called. */
async function* droppable<T>(
  messages: AsyncIterable<T>,
  drops: Set<(reason: unknown) => void>,
): AsyncGenerator<T> {
  const iterator = messages[Symbol.asyncIterator]();
  let drop: (reason: unknown) => void = () => undefined;
  const dropped = new Promise<never>((_, reject) => {
    drop = reject;
  });
  dropped.catch(() => undefined);
  drops.add(drop);
  try {
    for (;;) {
      const next = await Promise.race([iterator.next(), dropped]);
      if (next.done) {
        return;
      }
      yield next.value;
    }
  } finally {
    drops.delete(drop);
    void iterator.return?.();
  }
}

/** The Connect code the real server answers each of its codes with. */
const CONNECT_CODES: Partial<Record<ErrorCode, Code>> = {
  [ErrorCode.UNAUTHENTICATED]: Code.Unauthenticated,
  [ErrorCode.RATE_LIMITED]: Code.ResourceExhausted,
  [ErrorCode.SERVICE_UNAVAILABLE]: Code.Unavailable,
  [ErrorCode.TIMEOUT]: Code.DeadlineExceeded,
  [ErrorCode.INTERNAL]: Code.Internal,
  [ErrorCode.VALIDATION_ERROR]: Code.InvalidArgument,
  [ErrorCode.GAME_NOT_FOUND]: Code.NotFound,
  [ErrorCode.VERSION_CONFLICT]: Code.Aborted,
  [ErrorCode.NOT_HOST]: Code.PermissionDenied,
  [ErrorCode.NOT_SEATED]: Code.PermissionDenied,
  [ErrorCode.NOT_ADMIN]: Code.PermissionDenied,
  [ErrorCode.USER_NOT_FOUND]: Code.NotFound,
  [ErrorCode.INVALID_CURSOR]: Code.InvalidArgument,
};

/**
 * An error as the server's code answers it, with its ErrorDetail. A handler
 * throws it. Codes of the rules are `failed_precondition`, as on the server.
 */
export function serverError(
  code: ErrorCode,
  params: Record<string, string> = {},
  traceId = "0123456789abcdef0123456789abcdef",
): ConnectError {
  return new ConnectError(
    `ERROR_CODE_${ErrorCode[code]}`,
    CONNECT_CODES[code] ?? Code.FailedPrecondition,
    undefined,
    [{ desc: ErrorDetailSchema, value: { code, params, traceId } }],
  );
}

/** A user, with whatever a test does not say filled in. */
export function aUser(
  fields: Partial<Pick<User, "id" | "displayName" | "admin">> = {},
): User {
  return create(UserSchema, {
    id: 1n,
    displayName: "Ada",
    admin: false,
    ...fields,
  });
}

/**
 * Settings as the server sends them: the defaults the page itself uses,
 * with whatever a test names.
 */
export function someSettings(
  fields: Partial<
    Pick<
      Settings,
      | "colourScheme"
      | "theme"
      | "locale"
      | "confirmCardPlay"
      | "pauseMs"
      | "pauseBetweenTricks"
      | "pauseAtRoundEnd"
    >
  > = {},
): Settings {
  return create(SettingsSchema, {
    colourScheme: ColourScheme.SYSTEM,
    locale: Locale.BROWSER,
    confirmCardPlay: true,
    pauseMs: 2000,
    pauseBetweenTricks: true,
    pauseAtRoundEnd: true,
    ...fields,
  });
}
