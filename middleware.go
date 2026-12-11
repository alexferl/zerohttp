package zerohttp

import (
	"log/slog"

	"go.zerohttp.dev/zerohttp/v2/middleware/recover"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestbodysize"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestid"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestlogger"
	"go.zerohttp.dev/zerohttp/v2/middleware/securityheaders"
)

// DefaultMiddlewares returns the default set of middlewares with the provided configuration.
// The returned middlewares are applied in the following order:
//   - RequestID: Assigns a unique request ID to each request
//   - Recover: Recovers from panics and logs errors
//   - RequestLogger: Logs HTTP requests and responses
//   - SecurityHeaders: Adds security-related HTTP headers
//   - RequestBodySize: Limits the maximum request body size
//
// RequestLogger runs outside RequestBodySize because it only tees the request
// body as the handler reads it. Placing the body limit inside body-capturing
// middleware keeps http.MaxBytesReader authoritative: the handler reads through
// it, so oversized bodies still fail with *http.MaxBytesError.
func DefaultMiddlewares(cfg Config, logger *slog.Logger) []MiddlewareFunc {
	// Sync RequestID header configuration with Recover config
	recoverConfig := cfg.Recover
	recoverConfig.RequestIDHeader = cfg.RequestID.Header
	if recoverConfig.Logger == nil {
		recoverConfig.Logger = logger
	}

	requestLoggerConfig := cfg.RequestLogger
	if requestLoggerConfig.Logger == nil {
		requestLoggerConfig.Logger = logger
	}

	return []MiddlewareFunc{
		requestid.New(cfg.RequestID),
		recover.New(recoverConfig),
		requestlogger.New(requestLoggerConfig),
		securityheaders.New(cfg.SecurityHeaders),
		requestbodysize.New(cfg.RequestBodySize),
	}
}
