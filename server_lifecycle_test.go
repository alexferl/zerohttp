package zerohttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestServer_RegisterPreShutdownHook(t *testing.T) {
	server := New()

	called := false
	server.RegisterPreShutdownHook("test-hook", func(ctx context.Context) error {
		called = true
		return nil
	})

	zhtest.AssertEqual(t, 1, len(server.preShutdownHooks))
	zhtest.AssertEqual(t, "test-hook", server.preShutdownHooks[0].Name)

	// Verify hook works
	err := server.preShutdownHooks[0].Hook(context.Background())
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, called)
}

func TestServer_RegisterShutdownHook(t *testing.T) {
	server := New()

	called := false
	server.RegisterShutdownHook("test-hook", func(ctx context.Context) error {
		called = true
		return nil
	})

	zhtest.AssertEqual(t, 1, len(server.shutdownHooks))
	zhtest.AssertEqual(t, "test-hook", server.shutdownHooks[0].Name)

	err := server.shutdownHooks[0].Hook(context.Background())
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, called)
}

func TestServer_RegisterPostShutdownHook(t *testing.T) {
	server := New()

	called := false
	server.RegisterPostShutdownHook("test-hook", func(ctx context.Context) error {
		called = true
		return nil
	})

	zhtest.AssertEqual(t, 1, len(server.postShutdownHooks))
	zhtest.AssertEqual(t, "test-hook", server.postShutdownHooks[0].Name)

	err := server.postShutdownHooks[0].Hook(context.Background())
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, called)
}

func TestServer_Shutdown_WithPreShutdownHooks(t *testing.T) {
	server, _ := testServerWithListener(t, Config{})

	var order []string
	server.RegisterPreShutdownHook("hook-1", func(ctx context.Context) error {
		order = append(order, "hook-1")
		return nil
	})
	server.RegisterPreShutdownHook("hook-2", func(ctx context.Context) error {
		order = append(order, "hook-2")
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 2, len(order))
	zhtest.AssertEqual(t, "hook-1", order[0])
	zhtest.AssertEqual(t, "hook-2", order[1])
}

func TestServer_Shutdown_WithPostShutdownHooks(t *testing.T) {
	server, _ := testServerWithListener(t, Config{})

	var order []string
	server.RegisterPostShutdownHook("hook-1", func(ctx context.Context) error {
		order = append(order, "hook-1")
		return nil
	})
	server.RegisterPostShutdownHook("hook-2", func(ctx context.Context) error {
		order = append(order, "hook-2")
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 2, len(order))
	zhtest.AssertEqual(t, "hook-1", order[0])
	zhtest.AssertEqual(t, "hook-2", order[1])
}

func TestServer_Shutdown_WithShutdownHooks(t *testing.T) {
	server, _ := testServerWithListener(t, Config{})

	var mu sync.Mutex
	var calls []string
	server.RegisterShutdownHook("hook-1", func(ctx context.Context) error {
		mu.Lock()
		calls = append(calls, "hook-1")
		mu.Unlock()
		return nil
	})
	server.RegisterShutdownHook("hook-2", func(ctx context.Context) error {
		mu.Lock()
		calls = append(calls, "hook-2")
		mu.Unlock()
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)

	mu.Lock()
	zhtest.AssertEqual(t, 2, len(calls))
	mu.Unlock()
}

func TestServer_Shutdown_HooksContinueOnError(t *testing.T) {
	server, _ := testServerWithListener(t, Config{})

	var calls []string
	server.RegisterPreShutdownHook("failing-hook", func(ctx context.Context) error {
		calls = append(calls, "failing")
		return errors.New("hook error")
	})
	server.RegisterPreShutdownHook("success-hook", func(ctx context.Context) error {
		calls = append(calls, "success")
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	// Shutdown should complete without returning the hook error
	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)

	// Both hooks should have been called
	zhtest.AssertEqual(t, 2, len(calls))
	zhtest.AssertEqual(t, "failing", calls[0])
	zhtest.AssertEqual(t, "success", calls[1])
}

func TestServer_Shutdown_HooksRespectContextCancellation(t *testing.T) {
	server, _ := testServerWithListener(t, Config{})

	// Create a context that's already cancelled
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	called := false
	server.RegisterPreShutdownHook("should-not-run", func(ctx context.Context) error {
		called = true
		return nil
	})

	err := server.Shutdown(ctx)
	zhtest.AssertErrorIs(t, err, context.Canceled)

	// Hook should not have been called due to cancelled context
	zhtest.AssertFalse(t, called)
}

func TestServer_ConfigWithShutdownHooks(t *testing.T) {
	var preCalled, shutdownCalled, postCalled bool

	server := New(configWithListener(t, Config{
		Lifecycle: LifecycleConfig{
			PreShutdownHooks: []ShutdownHookConfig{
				{Name: "pre", Hook: func(ctx context.Context) error {
					preCalled = true
					return nil
				}},
			},
			ShutdownHooks: []ShutdownHookConfig{
				{Name: "shutdown", Hook: func(ctx context.Context) error {
					shutdownCalled = true
					return nil
				}},
			},
			PostShutdownHooks: []ShutdownHookConfig{
				{Name: "post", Hook: func(ctx context.Context) error {
					postCalled = true
					return nil
				}},
			},
		},
	}))

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, preCalled)
	zhtest.AssertTrue(t, shutdownCalled)
	zhtest.AssertTrue(t, postCalled)
}

// ============================================================================
// Startup Hook Tests
// ============================================================================

func TestServer_RegisterPreStartupHook(t *testing.T) {
	server := New()

	called := false
	server.RegisterPreStartupHook("test-hook", func(ctx context.Context) error {
		called = true
		return nil
	})

	zhtest.AssertEqual(t, 1, len(server.preStartupHooks))
	zhtest.AssertEqual(t, "test-hook", server.preStartupHooks[0].Name)

	err := server.preStartupHooks[0].Hook(context.Background())
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, called)
}

func TestServer_RegisterStartupHook(t *testing.T) {
	server := New()

	called := false
	server.RegisterStartupHook("test-hook", func(ctx context.Context) error {
		called = true
		return nil
	})

	zhtest.AssertEqual(t, 1, len(server.startupHooks))
	zhtest.AssertEqual(t, "test-hook", server.startupHooks[0].Name)

	err := server.startupHooks[0].Hook(context.Background())
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, called)
}

func TestServer_RegisterPostStartupHook(t *testing.T) {
	server := New()

	called := false
	server.RegisterPostStartupHook("test-hook", func(ctx context.Context) error {
		called = true
		return nil
	})

	zhtest.AssertEqual(t, 1, len(server.postStartupHooks))
	zhtest.AssertEqual(t, "test-hook", server.postStartupHooks[0].Name)

	err := server.postStartupHooks[0].Hook(context.Background())
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, called)
}

func TestServer_StartupHooks_RunInOrder(t *testing.T) {
	var order []string
	var mu sync.Mutex
	hooksDone := make(chan struct{})
	server := New(configWithListener(t, Config{
		Lifecycle: LifecycleConfig{
			StartupHooks: []StartupHookConfig{
				{Name: "hook-1", Hook: func(ctx context.Context) error {
					mu.Lock()
					order = append(order, "hook-1")
					mu.Unlock()
					return nil
				}},
				{Name: "hook-2", Hook: func(ctx context.Context) error {
					mu.Lock()
					order = append(order, "hook-2")
					mu.Unlock()
					return nil
				}},
			},
			PostStartupHooks: []StartupHookConfig{
				{Name: "done", Hook: func(ctx context.Context) error {
					close(hooksDone)
					return nil
				}},
			},
		},
	}))

	// Start server in goroutine
	go func() {
		_ = server.Start(context.Background())
	}()

	// Wait for hooks to complete
	select {
	case <-hooksDone:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "timeout waiting for hooks")
	}

	// Shutdown to clean up
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	mu.Lock()
	defer mu.Unlock()
	zhtest.AssertEqual(t, 2, len(order))
	zhtest.AssertEqual(t, "hook-1", order[0])
	zhtest.AssertEqual(t, "hook-2", order[1])
}

func TestServer_StartupHook_FailsServerStart(t *testing.T) {
	hookRan := make(chan bool, 1)
	server := New(configWithListener(t, Config{
		Lifecycle: LifecycleConfig{
			StartupHooks: []StartupHookConfig{
				{Name: "failing-hook", Hook: func(ctx context.Context) error {
					hookRan <- true
					return errors.New("startup failed")
				}},
			},
		},
	}))

	// Start in goroutine since it blocks
	errChan := make(chan error, 1)
	go func() {
		errChan <- server.Start(context.Background())
	}()

	// Wait for hook to run or timeout
	var hookRanOK bool
	select {
	case <-hookRan:
		hookRanOK = true
	case <-time.After(500 * time.Millisecond):
		hookRanOK = false
	}
	zhtest.AssertTrue(t, hookRanOK)

	// Wait for Start() to return
	var startErr error
	var gotErr bool
	select {
	case startErr = <-errChan:
		gotErr = true
	case <-time.After(500 * time.Millisecond):
		gotErr = false
	}
	zhtest.AssertTrue(t, gotErr)
	zhtest.AssertError(t, startErr)
}

func TestServer_StartupHook_StopsOnFirstError(t *testing.T) {
	var calls []string
	var mu sync.Mutex
	server := New(configWithListener(t, Config{
		Lifecycle: LifecycleConfig{
			StartupHooks: []StartupHookConfig{
				{Name: "first", Hook: func(ctx context.Context) error {
					mu.Lock()
					calls = append(calls, "first")
					mu.Unlock()
					return errors.New("first failed")
				}},
				{Name: "second", Hook: func(ctx context.Context) error {
					mu.Lock()
					calls = append(calls, "second")
					mu.Unlock()
					return nil
				}},
			},
		},
	}))

	go func() {
		_ = server.Start(context.Background())
	}()

	// Give time for startup hooks to run
	time.Sleep(50 * time.Millisecond)

	// Shutdown to clean up
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	mu.Lock()
	defer mu.Unlock()

	// Only first hook should have run
	zhtest.AssertEqual(t, 1, len(calls))
	if len(calls) > 0 {
		zhtest.AssertEqual(t, "first", calls[0])
	}
}

func TestServer_Shutdown_DuringStartupHook(t *testing.T) {
	hookEntered := make(chan struct{})
	var mu sync.Mutex
	shutdownHookCalls := 0

	server := New(configWithListener(t, Config{
		Lifecycle: LifecycleConfig{
			StartupHooks: []StartupHookConfig{
				{Name: "blocking", Hook: func(ctx context.Context) error {
					close(hookEntered)
					<-ctx.Done()
					return ctx.Err()
				}},
			},
			ShutdownHooks: []ShutdownHookConfig{
				{Name: "count", Hook: func(ctx context.Context) error {
					mu.Lock()
					shutdownHookCalls++
					mu.Unlock()
					return nil
				}},
			},
		},
	}))

	startDone := make(chan error, 1)
	go func() {
		startDone <- server.Start(context.Background())
	}()

	select {
	case <-hookEntered:
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "startup hook did not run")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	zhtest.AssertNoError(t, server.Shutdown(ctx))

	select {
	case err := <-startDone:
		// Shutdown during startup is not a startup failure.
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "Start() did not return after shutdown")
	}

	mu.Lock()
	zhtest.AssertEqual(t, 1, shutdownHookCalls)
	mu.Unlock()

	// A second shutdown must not run the hooks again.
	zhtest.AssertNoError(t, server.Shutdown(ctx))
	mu.Lock()
	zhtest.AssertEqual(t, 1, shutdownHookCalls)
	mu.Unlock()
}

func TestServer_StartupHook_ViaRegisterMethod(t *testing.T) {
	var order []string
	var mu sync.Mutex
	hooksDone := make(chan struct{})
	server, _ := testServerWithListener(t, Config{})

	server.RegisterStartupHook("hook-a", func(ctx context.Context) error {
		mu.Lock()
		order = append(order, "hook-a")
		mu.Unlock()
		return nil
	})
	server.RegisterStartupHook("hook-b", func(ctx context.Context) error {
		mu.Lock()
		order = append(order, "hook-b")
		mu.Unlock()
		return nil
	})

	// Also add some via config (simulating what New() does with c.StartupHooks)
	server.startupHooks = append(server.startupHooks, StartupHookConfig{
		Name: "hook-config",
		Hook: func(ctx context.Context) error {
			mu.Lock()
			order = append(order, "hook-config")
			mu.Unlock()
			return nil
		},
	})

	// Add post-startup hook to signal completion
	server.postStartupHooks = append(server.postStartupHooks, StartupHookConfig{
		Name: "done",
		Hook: func(ctx context.Context) error {
			close(hooksDone)
			return nil
		},
	})

	go func() {
		_ = server.Start(context.Background())
	}()

	// Wait for hooks to complete
	select {
	case <-hooksDone:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "timeout waiting for hooks")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	// Should have 3 hooks: hook-a, hook-b, hook-config
	mu.Lock()
	defer mu.Unlock()
	zhtest.AssertEqual(t, 3, len(order))
}

func TestServer_StartupHookOrder(t *testing.T) {
	var order []string
	var mu sync.Mutex
	hooksDone := make(chan struct{})
	server := New(configWithListener(t, Config{
		Lifecycle: LifecycleConfig{
			PreStartupHooks: []StartupHookConfig{
				{Name: "pre", Hook: func(ctx context.Context) error {
					mu.Lock()
					order = append(order, "pre")
					mu.Unlock()
					return nil
				}},
			},
			StartupHooks: []StartupHookConfig{
				{Name: "startup", Hook: func(ctx context.Context) error {
					mu.Lock()
					order = append(order, "startup")
					mu.Unlock()
					return nil
				}},
			},
			PostStartupHooks: []StartupHookConfig{
				{Name: "post", Hook: func(ctx context.Context) error {
					mu.Lock()
					order = append(order, "post")
					mu.Unlock()
					close(hooksDone)
					return nil
				}},
			},
		},
	}))

	go func() {
		_ = server.Start(context.Background())
	}()

	// Wait for hooks to complete
	select {
	case <-hooksDone:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "timeout waiting for hooks")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	mu.Lock()
	defer mu.Unlock()
	zhtest.AssertEqual(t, 3, len(order))
	zhtest.AssertEqual(t, "pre", order[0])
	zhtest.AssertEqual(t, "startup", order[1])
	zhtest.AssertEqual(t, "post", order[2])
}

func TestServer_PreStartupHook_FailsServerStart(t *testing.T) {
	server := New(configWithListener(t, Config{
		Lifecycle: LifecycleConfig{
			PreStartupHooks: []StartupHookConfig{
				{Name: "failing-hook", Hook: func(ctx context.Context) error {
					return errors.New("pre-startup failed")
				}},
			},
		},
	}))

	err := server.Start(context.Background())
	zhtest.AssertError(t, err)
	zhtest.AssertTrue(t, strings.Contains(err.Error(), "pre-startup hook \"failing-hook\" failed"))
}

func TestServer_StartupHook_FailsAndShutsDownServers(t *testing.T) {
	hookRan := make(chan bool, 1)
	server := New(configWithListener(t, Config{
		Lifecycle: LifecycleConfig{
			StartupHooks: []StartupHookConfig{
				{Name: "failing-hook", Hook: func(ctx context.Context) error {
					hookRan <- true
					return errors.New("startup failed")
				}},
			},
		},
	}))

	// Start should fail
	errChan := make(chan error, 1)
	go func() {
		errChan <- server.Start(context.Background())
	}()

	// Wait for hook to run or timeout
	var hookRanOK bool
	select {
	case <-hookRan:
		hookRanOK = true
	case <-time.After(500 * time.Millisecond):
		hookRanOK = false
	}
	zhtest.AssertTrue(t, hookRanOK)

	// Wait for Start() to return
	var startErr error
	var gotErr bool
	select {
	case startErr = <-errChan:
		gotErr = true
	case <-time.After(500 * time.Millisecond):
		gotErr = false
	}
	zhtest.AssertTrue(t, gotErr)
	zhtest.AssertError(t, startErr)
}

func TestServer_PostStartupHook_RunsAfterStartupHookCompletes(t *testing.T) {
	var order []string
	var startupComplete bool
	var mu sync.Mutex

	server := New(configWithListener(t, Config{
		Lifecycle: LifecycleConfig{
			StartupHooks: []StartupHookConfig{
				{Name: "slow-startup", Hook: func(ctx context.Context) error {
					time.Sleep(100 * time.Millisecond)
					mu.Lock()
					order = append(order, "startup")
					startupComplete = true
					mu.Unlock()
					return nil
				}},
			},
			PostStartupHooks: []StartupHookConfig{
				{Name: "post", Hook: func(ctx context.Context) error {
					mu.Lock()
					defer mu.Unlock()
					// Verify startup hook completed before this ran
					zhtest.AssertTrue(t, startupComplete)
					order = append(order, "post")
					return nil
				}},
			},
		},
	}))

	go func() {
		_ = server.Start(context.Background())
	}()

	time.Sleep(200 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)

	mu.Lock()
	defer mu.Unlock()

	zhtest.AssertEqual(t, 2, len(order))
	if len(order) >= 2 {
		zhtest.AssertEqual(t, "startup", order[0])
		zhtest.AssertEqual(t, "post", order[1])
	}
}

func TestServer_Shutdown_Idempotent(t *testing.T) {
	server := New()

	var mu sync.Mutex
	shutdownHookCalls := 0
	server.RegisterShutdownHook("count", func(ctx context.Context) error {
		mu.Lock()
		shutdownHookCalls++
		mu.Unlock()
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	zhtest.AssertNoError(t, server.Shutdown(ctx))

	// Concurrent calls wait for the first shutdown and do not repeat it.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			errs <- server.Shutdown(ctx)
		})
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		zhtest.AssertNoError(t, err)
	}

	mu.Lock()
	defer mu.Unlock()
	zhtest.AssertEqual(t, 1, shutdownHookCalls)
}

func TestServer_Shutdown_CanceledContextStopsServers(t *testing.T) {
	app := New(Config{
		HTTP: HTTPConfig{
			Addr: "127.0.0.1:0",
		},
	})
	app.GET("/ping", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.Text(w, http.StatusOK, "pong")
	}))

	startDone := make(chan error, 1)
	go func() {
		startDone <- app.Start(context.Background())
	}()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = app.Shutdown(ctx)
	})

	var addr net.Addr
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if addr = app.ListenerAddr(); addr != nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	zhtest.AssertNotNil(t, addr)
	resp := getEventually(t, "http://"+addr.String()+"/ping")
	_ = resp.Body.Close()

	// An already-cancelled shutdown context must still stop the servers.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	zhtest.AssertErrorIs(t, app.Shutdown(ctx), context.Canceled)

	select {
	case err := <-startDone:
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "Start did not return after canceled-context shutdown")
	}

	// The listener is closed, so new requests are refused.
	_, err := http.Get("http://" + addr.String() + "/ping")
	zhtest.AssertError(t, err)
}

func TestServer_StartupHooksRunBeforeAccepting(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})

	app := New(Config{
		HTTP: HTTPConfig{
			Addr: "127.0.0.1:0",
		},
		Lifecycle: LifecycleConfig{
			StartupHooks: []StartupHookConfig{
				{Name: "gate", Hook: func(ctx context.Context) error {
					close(entered)
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}},
			},
		},
	})
	app.GET("/ping", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return R.Text(w, http.StatusOK, "pong")
	}))

	go func() { _ = app.Start(context.Background()) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = app.Shutdown(ctx)
	})

	select {
	case <-entered:
	case <-time.After(time.Second):
		zhtest.AssertFail(t, "startup hook did not run")
	}

	// Hooks run before listeners are bound, so there is no address to serve on.
	zhtest.AssertNil(t, app.ListenerAddr())

	close(release)

	var addr net.Addr
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if addr = app.ListenerAddr(); addr != nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	zhtest.AssertNotNil(t, addr)

	resp := getEventually(t, "http://"+addr.String()+"/ping")
	_ = resp.Body.Close()
	zhtest.AssertEqual(t, http.StatusOK, resp.StatusCode)
}

func TestServer_Start_ContextCanceledBeforeStart(t *testing.T) {
	server := New(configWithListener(t, Config{}))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := server.Start(ctx)
	zhtest.AssertErrorIs(t, err, context.Canceled)
}

func TestServer_Start_ContextCancellationShutsDown(t *testing.T) {
	started := make(chan struct{})
	server := New(configWithListener(t, Config{
		Lifecycle: LifecycleConfig{
			PostStartupHooks: []StartupHookConfig{{
				Name: "started",
				Hook: func(context.Context) error {
					close(started)
					return nil
				},
			}},
		},
	}))

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- server.Start(ctx)
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "timeout waiting for post-startup hook")
	}
	cancel()

	select {
	case err := <-errCh:
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		zhtest.AssertFail(t, "Start did not return after context cancellation")
	}

	zhtest.AssertEqual(t, stateStopped, server.state)
}
