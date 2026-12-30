.PHONY: dev-backend dev-frontend build test

dev-backend:
	cd backend && go run ./cmd/server

dev-frontend:
	cd frontend && npm run dev

build:
	mkdir -p bin
	cd backend && go build -o ../bin/recruitpulse ./cmd/server
	cd frontend && npm run build

test:
	cd backend && go test ./...
	cd frontend && npm run build
