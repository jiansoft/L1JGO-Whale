.PHONY: build run web clean tidy check testbot cover

BINARY=l1jgo

build:
	go build -o bin/$(BINARY) ./cmd/l1jgo

run: build
	./bin/$(BINARY)

# 唯讀狀態網頁（詳見 docs/WEB.md）
web:
	go run ./cmd/l1jgo-web

clean:
	rm -rf bin/

tidy:
	go mod tidy

# 快速驗證：編譯 + 靜態分析
check:
	go build ./...
	go vet ./...

# 編譯測試客戶端
testbot:
	go build -o bin/testbot ./cmd/testbot

# 逐套件涵蓋率檢查（門檻 95%，需要 L1JGO_TEST_DSN）
cover:
	bash tools/check_coverage.sh 95
