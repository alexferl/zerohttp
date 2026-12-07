BENCH_COUNT ?= 6
BENCH_CPU ?= 1,4,12

.PHONY: bench compare

bench:
	go test -run xxx -bench . -benchmem -count=$(BENCH_COUNT) -cpu=$(BENCH_CPU) -timeout 30m > results.txt

compare: bench
	benchstat results.txt
