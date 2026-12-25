#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

if [[ -z "${COMPOSE:-}" ]]; then
	if docker compose version >/dev/null 2>&1; then
		COMPOSE="docker compose"
	elif podman compose version >/dev/null 2>&1; then
		COMPOSE="podman compose"
	else
		echo "dev.sh: neither 'docker compose' nor 'podman compose' is available" >&2
		exit 1
	fi
fi

if [[ ! -f dev.toml ]]; then
	key=$(openssl rand -base64 32)
	awk -v key="$key" '/^\[/ { s = ($0 == "[secrets]") } s && $0 == "key = \"\"" { $0 = "key = \"" key "\"" } { print }' config.example.toml >dev.toml
	grep -qxF "key = \"$key\"" dev.toml || { rm -f dev.toml; echo "dev.sh: config.example.toml has no key = \"\" under [secrets]" >&2; exit 1; }
	echo "dev.sh: created dev.toml from config.example.toml with a generated secrets.key; fill in app.public_url, auth.root_ids and valkey.url, and export MADOUMAKI_TELEGRAM_TOKEN, then rerun." >&2
	exit 1
fi

compose_file=deploy/compose.dev.yaml
# podman 不会替绑定挂载建源目录，目录不在就起不来。
mkdir -p data/valkey data/postgres
if [[ "${PG:-}" == "1" ]]; then
	$COMPOSE -f "$compose_file" --profile pg up -d valkey postgres
	export MADOUMAKI_DATABASE_DRIVER=postgres
	export MADOUMAKI_DATABASE_DSN='postgres://madoumaki:madoumaki@127.0.0.1:5432/madoumaki?sslmode=disable'
else
	$COMPOSE -f "$compose_file" up -d valkey
fi

pids=()
cleanup() {
	trap - EXIT INT TERM
	for pid in "${pids[@]}"; do
		# go run 会再派生出真正的服务进程，只杀 go run 本身会留下孤儿进程，所以按进程组杀。
		kill -- "-$pid" 2>/dev/null || kill "$pid" 2>/dev/null || true
	done
	wait 2>/dev/null || true
	# 服务退出前还要用 Valkey，所以等进程都退完再关容器；不带 --profile pg 时 postgres 不会被关掉。
	$COMPOSE -f "$compose_file" --profile pg --profile s3 down
}
trap cleanup EXIT INT TERM

set -m
go run ./cmd/madoumaki serve --config dev.toml &
pids+=($!)
pnpm -C web dev &
pids+=($!)
set +m

wait -n "${pids[@]}"
