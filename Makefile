.PHONY: install check build start dev bundle-team

install:
	pnpm --dir frontend install
	pnpm --dir engine install
	go mod download

check:
	go test ./...
	python3 -m unittest discover -s scripts -p 'test_*.py'
	node --test frontend/src/features/*.test.mjs
	pnpm --dir frontend build

build:
	pnpm --dir frontend build
	go build -o .data/skill-eval ./cmd/skill-eval

# 生成目录放在项目之外，避免会话沿祖先目录加载个人 CLAUDE.md
WORK_ROOT ?= $(HOME)/skill-eval-work
start:
	go run ./cmd/skill-eval -root . -work-root $(WORK_ROOT)

dev:
	pnpm --dir frontend dev

# 团队服务部署包：服务器上不用 Node/pnpm；前端在本机构建好带过去。
TEAM_OS ?= linux
TEAM_ARCH ?= amd64
TEAM_OUT := .data/team-bundle/skill-eval
bundle-team:
	pnpm --dir frontend build
	rm -rf .data/team-bundle && mkdir -p $(TEAM_OUT)/frontend $(TEAM_OUT)/skill $(TEAM_OUT)/scripts
	GOOS=$(TEAM_OS) GOARCH=$(TEAM_ARCH) CGO_ENABLED=0 go build -o $(TEAM_OUT)/skill-eval ./cmd/skill-eval
	cp -R frontend/dist $(TEAM_OUT)/frontend/
	cp -R skill/skill-eval $(TEAM_OUT)/skill/
	cp scripts/skill_eval.py scripts/team_client.py scripts/doubao_protocol.py scripts/result_pipeline.py $(TEAM_OUT)/scripts/
	COPYFILE_DISABLE=1 tar -C .data/team-bundle -czf .data/skill-eval-team-$(TEAM_OS)-$(TEAM_ARCH).tgz skill-eval
	@echo "部署包：.data/skill-eval-team-$(TEAM_OS)-$(TEAM_ARCH).tgz"
