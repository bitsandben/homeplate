.PHONY: css css-watch build test docker docker-vpn dev

css:
	cd internal/web && npx tailwindcss -c tailwind.config.js \
		-i ./static/input.css \
		-o ./static/tailwind.css --minify

css-watch:
	cd internal/web && npx tailwindcss -c tailwind.config.js \
		-i ./static/input.css \
		-o ./static/tailwind.css \
		--watch

build: css
	go build -o homeplate ./cmd/homeplate

test:
	go test ./...

docker:
	docker build -t homeplate .

docker-vpn:
	docker build -f Dockerfile.vpn -t homeplate-vpn .

dev:  ## Run 'make css-watch' in a separate terminal to auto-rebuild styles
	go run ./cmd/homeplate
