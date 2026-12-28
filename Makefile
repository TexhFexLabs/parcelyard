# Everything runs with nice, so the computer stays usable.
.PHONY: run ui build test image

# Build and start: http://localhost:8080
run: build
	PARCELYARD_RESERVE_GB=1 ./bin/parcelyard serve

build: ui
	nice go build -trimpath -o bin/parcelyard ./cmd/parcelyard

ui: web/node_modules
	cd web && nice npx ng build
	@touch internal/ui/dist/.gitkeep

web/node_modules: web/package-lock.json
	cd web && nice npm ci --no-audit --no-fund
	@touch web/node_modules

test: web/node_modules
	nice go vet ./...
	nice go test ./...
	cd web && nice npx ng test --watch=false

# Image for this computer, PARCELYARD_IMAGE=parcelyard:local in .env starts it. For another one: docker buildx build --platform linux/amd64 ...
image:
	docker build -t parcelyard:local .
