// Package log provides logging helpers for zerohttp.
//
// zerohttp uses [log/slog] directly. Framework code logs through the logger in
// [Config], which is available on the server and in every request context.
// There is no custom logger interface and no process-global logger.
//
// # Default Logger
//
// By default, zerohttp uses [slog.Default]:
//
//	app := zh.New()
//
// To use the framework's text logger instead:
//
//	app := zh.New(zh.Config{
//	    Logger: log.NewDefaultLogger(),
//	})
//
// # Custom Logger
//
// Provide any [slog.Logger], including one with a JSON or custom handler:
//
//	app := zh.New(zh.Config{
//	    Logger: slog.New(slog.NewJSONHandler(os.Stdout, nil)),
//	})
//
// # Request Context
//
// The server stores its logger in each request context. Middleware and
// handlers can retrieve it:
//
//	logger := log.FromContext(r.Context())
//	logger.InfoContext(r.Context(), "request completed", "status", status)
//
// Use [WithLogger] when constructing a request or background context that
// should carry a specific logger:
//
//	ctx := log.WithLogger(context.Background(), logger)
//
// # Standard Library Bridge
//
// Use [StdLogger] for integrations that require a *log.Logger:
//
//	server := &http.Server{
//	    ErrorLog: log.StdLogger(logger),
//	}
//
// # Levels
//
// Rate and filter with slog levels on the handler:
//
//	handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
//	    Level: slog.LevelDebug,
//	})
//	logger := slog.New(handler)
//
// slog does not provide Fatal. Log the error and exit explicitly:
//
//	logger.Error("startup failed", "error", err)
//	os.Exit(1)
package log
