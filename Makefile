export PATH := $(HOME)/.local/go/bin:$(PATH)

.PHONY: dev dev-server dev-web test build run clean

# 开发：Go 38417 + Vite 38418（两个进程并行）
dev:
	@$(MAKE) -j2 dev-server dev-web

dev-server:
	cd server && go run ./cmd/server

dev-web:
	cd web && pnpm dev

# 所有自动化验证
test:
	cd server && go test ./... -count=1
	cd web && pnpm exec vue-tsc --noEmit
	cd web && pnpm build

# 生产单端口：把前端产物拷进 embed 目录后编译
build:
	cd web && pnpm build
	rm -rf server/internal/web/dist
	mkdir -p server/internal/web/dist
	cp -r web/dist/. server/internal/web/dist/
	touch server/internal/web/dist/.keep
	cd server && go build -buildvcs=false -o bin/server ./cmd/server

run:
	./server/bin/server

clean:
	rm -rf server/bin web/dist server/internal/web/dist/*
	touch server/internal/web/dist/.keep
