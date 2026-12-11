module github.com/alexferl/zerohttp/examples/http3_autocert

go 1.27.0

require (
	github.com/alexferl/zerohttp v1.0.1
	github.com/quic-go/quic-go v0.59.1
	golang.org/x/crypto v0.60.0
)

require (
	github.com/quic-go/qpack v0.6.0 // indirect
	go.uber.org/mock v0.6.0 // indirect
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/alexferl/zerohttp => ../../..
