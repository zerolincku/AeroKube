#!/usr/bin/env bash
#
# scripts/init-project.sh
# 用于将当前模板仓库一键重命名为指定的 Go Module 与应用名称。
#
# 用法:
#   ./scripts/init-project.sh <new-module-path> [new-app-name]
# 示例:
#   ./scripts/init-project.sh github.com/myorg/order-service order-service
#

set -euo pipefail

OLD_MODULE="go-template"
OLD_APP="go_template"
OLD_APP_DASH="go-template"

if [ $# -lt 1 ]; then
  echo "用法: $0 <new-module-path> [new-app-name]"
  echo "示例: $0 github.com/myorg/order-service order-service"
  exit 1
fi

NEW_MODULE="$1"
NEW_APP="${2:-$(basename "$NEW_MODULE")}"

# 规范化应用命名: 中划线版本与下划线版本
NEW_APP_DASH="$(echo "$NEW_APP" | tr '_' '-')"
NEW_APP_SNAKE="$(echo "$NEW_APP" | tr '-' '_')"
NEW_APP_UPPER="$(echo "$NEW_APP_SNAKE" | tr '[:lower:]' '[:upper:]')"

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "==> 开始重命名模板项目..."
echo "  旧模块: ${OLD_MODULE} -> 新模块: ${NEW_MODULE}"
echo "  旧应用: ${OLD_APP_DASH} (${OLD_APP}) -> 新应用: ${NEW_APP_DASH} (${NEW_APP_SNAKE})"

# 跨平台 sed 替换辅助函数 (兼容 macOS 与 Linux)
safe_sed() {
  local pattern="$1"
  local file="$2"
  if [ -f "$file" ]; then
    case "$(uname -s)" in
      Darwin*) sed -i '' "$pattern" "$file" ;;
      *)       sed -i "$pattern" "$file" ;;
    esac
  fi
}

# 1. 替换 go.mod 中的 module 定义
echo "==> 更新 go.mod..."
safe_sed "s|^module ${OLD_MODULE}|module ${NEW_MODULE}|g" go.mod

# 2. 替换所有 Go 代码中的 import 路径、默认前缀与测试环境变量
echo "==> 更新所有 .go 文件中的 import 路径与测试环境变量..."
find . -type f -name "*.go" -not -path "*/.git/*" -not -path "*/vendor/*" -not -path "*/node_modules/*" | while read -r file; do
  safe_sed "s|\"${OLD_MODULE}/|\"${NEW_MODULE}/|g" "$file"
  safe_sed "s|GO_TEMPLATE_|${NEW_APP_UPPER}_|g" "$file"
done
safe_sed "s|\"go-template:\"|\"${NEW_APP_DASH}:\"|g" internal/config/config.go

# 3. 替换 Makefile 中的配置
echo "==> 更新 Makefile..."
safe_sed "s|go_template|${NEW_APP_SNAKE}|g" Makefile
safe_sed "s|go-template|${NEW_APP_DASH}|g" Makefile
safe_sed "s|GO_TEMPLATE_|${NEW_APP_UPPER}_|g" Makefile

# 4. 替换 docker-compose.yml
echo "==> 更新 docker-compose.yml..."
safe_sed "s|go-template|${NEW_APP_DASH}|g" docker-compose.yml
safe_sed "s|go_template|${NEW_APP_SNAKE}|g" docker-compose.yml

# 5. 替换 Dockerfile_pg_pgmq 及 Postgres 初始化脚本 (防止容器启动 FATAL 崩溃)
echo "==> 更新 Docker 及数据库初始化脚本..."
safe_sed "s|go_template|${NEW_APP_SNAKE}|g" docker/postgres/initdb/001_enable_pgmq.sql
safe_sed "s|go-template|${NEW_APP_DASH}|g" Dockerfile_pg_pgmq
safe_sed "s|go_template|${NEW_APP_SNAKE}|g" Dockerfile_pg_pgmq

# 6. 替换 configs/ 配置文件
echo "==> 更新配置文件模板与本地配置..."
safe_sed "s|go_template|${NEW_APP_SNAKE}|g" configs/config.yaml.example
safe_sed "s|go-template:|${NEW_APP_DASH}:|g" configs/config.yaml.example
safe_sed "s|go_template|${NEW_APP_SNAKE}|g" configs/config.yaml
safe_sed "s|go-template:|${NEW_APP_DASH}:|g" configs/config.yaml

# 7. 替换 README.md 及 docs/ 项目名称与环境变量
echo "==> 更新文档中的项目名称与测试环境变量..."
safe_sed "s|# ${OLD_MODULE}|# ${NEW_APP_DASH}|g" README.md
safe_sed "s|go-template-postgres|${NEW_APP_DASH}-postgres|g" README.md
safe_sed "s|go_template|${NEW_APP_SNAKE}|g" README.md
find docs -type f -name "*.md" 2>/dev/null | while read -r file; do
  safe_sed "s|GO_TEMPLATE_|${NEW_APP_UPPER}_|g" "$file"
  safe_sed "s|go-template-postgres|${NEW_APP_DASH}-postgres|g" "$file"
  safe_sed "s|go_template|${NEW_APP_SNAKE}|g" "$file"
  safe_sed "s|go-template|${NEW_APP_DASH}|g" "$file"
done

# 8. 更新 Go 依赖并运行检查
echo "==> 执行 go mod tidy..."
go mod tidy

echo "==> 验证架构规范..."
if command -v go-arch-lint >/dev/null 2>&1; then
  go-arch-lint check
else
  echo "  (提示: 未安装 go-arch-lint，跳过架构检查)"
fi

echo "==> 项目初始化完成！"
echo "建议执行: make test 或 make verify 校验项目完整性。"
