// Package hmacauth provides HMAC request signing authentication.
//
// HMAC authentication verifies request integrity using a shared secret
// and a signature generated from the request content (similar to AWS Signature v4).
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/hmacauth"
//
//	secrets := map[string]string{"key-id-1": "secret-for-key-1"}
//	app.Use(hmacauth.New(hmacauth.Config{
//	    CredentialStore: func(accessKeyID string) []string {
//	        if secret, ok := secrets[accessKeyID]; ok {
//	            return []string{secret}
//	        }
//	        return nil
//	    },
//	}))
//
// # Signing Requests
//
// Clients sign requests with a [Signer]:
//
//	signer := hmacauth.NewSigner("key-id-1", "secret-for-key-1")
//	err := signer.SignRequest(req)
//
// # Replay protection
//
// Requests are accepted inside the configured timestamp window. There is no
// server-side nonce cache; applications that must reject replays add a shared
// store at the application layer.
package hmacauth
