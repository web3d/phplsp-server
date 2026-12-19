#!/usr/bin/env bash
# Kate 的 LSP client 只能配 "program + argv"，没有 env 字段；而低内存模式
# (PHPLS_EVICT_SCAN_SRC) 与缓存目录 (PHPLS_USERDIR) 都只认环境变量，所以由本脚本
# 兜上这层再 exec 真二进制。工作区根不需要传：服务端认 initialize.rootUri。
#
# 可选环境变量（显式设置优先于本脚本默认）：
#   PHPLS_EVICT_SCAN_SRC  扫描到的文件源码不常驻，按需重读盘。本脚本默认置 1；置 0 关。
#   GOMEMLIMIT            Go 堆软上限。本脚本默认 300MiB（实测 legacy-cms 8576 个 php/42MB：
#                         不设时 RSS 641→735MB，设 300MiB 后 RSS 266→336MB，hover p50
#                         0.6→3.3ms、references/rename/workspace-symbol 耗时与命中数不变）。
#                         置 0/off 可关掉。
#   PHPLS_USERDIR         索引缓存目录。缺省由二进制决定（~/.cache/phpls-go/<root 哈希>）。
#   PHPLS_BIN             真二进制路径。缺省 <repo>/dist/phpls-server。
#   PHPLS_DEBUG=1         把解析出的执行计划打到 stderr（Kate 的 commandDebug 传 --debug 即触发）。
set -uo pipefail

H="$(cd "$(dirname "$(readlink -f "$0")")/.." && pwd)"
BIN="${PHPLS_BIN:-$H/dist/phpls-server}"

# Kate 会把工程根宏展开后的路径追加进来；服务端不读 argv，这里只消化 --debug。
ARGS=()
for a in "$@"; do
    case "$a" in
        --debug) PHPLS_DEBUG=1 ;;
        "") ;;
        *) ARGS+=("$a") ;;
    esac
done

export PHPLS_EVICT_SCAN_SRC="${PHPLS_EVICT_SCAN_SRC:-1}"
if [ -z "${GOMEMLIMIT:-}" ]; then
    export GOMEMLIMIT=300MiB
elif [ "$GOMEMLIMIT" = 0 ] || [ "$GOMEMLIMIT" = off ]; then
    unset GOMEMLIMIT
fi

if [ ! -x "$BIN" ]; then
    echo "phpls: 找不到可执行 $BIN —— 先 go build -o dist/phpls-server ./cmd/phpls-server" >&2
    exit 1
fi

if [ "${PHPLS_DEBUG:-0}" = 1 ]; then
    echo "phpls[evict=$PHPLS_EVICT_SCAN_SRC memlimit=${GOMEMLIMIT:-off} userdir=${PHPLS_USERDIR:-<default>}] exec: $BIN ${ARGS[*]:-}" >&2
fi

exec "$BIN" ${ARGS[@]+"${ARGS[@]}"}
