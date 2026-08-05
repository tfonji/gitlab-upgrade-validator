BINARY_NAME := validator
CMD_DIR     := ./cmd

.PHONY: build build-linux clean run tidy

# Default: build for the local machine (mac/linux/whatever you're on).
build:
	go build -o $(BINARY_NAME) $(CMD_DIR)

# Static Linux binary — what the pipeline actually runs. CGO_ENABLED=0
# means no glibc dependency, so it runs unmodified in a bare alpine
# image with no Go toolchain installed.
build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o $(BINARY_NAME) $(CMD_DIR)

clean:
	rm -f $(BINARY_NAME)
	rm -rf results/

run: build
	./$(BINARY_NAME) validate --config config.yaml --label local-run --out-dir results --json --html

tidy:
	go mod tidy
