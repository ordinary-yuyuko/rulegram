#!/usr/bin/env bash
# 构建全部版本的文档，合成一个站点：最新正式版在 /，每个小版本在 /vX.Y/（取这个小版本里最新的补丁版本），
# 当前检出的代码（master）在 /dev/。还没有正式版时，/ 也放当前代码。
# 每个版本下的 demo/ 是同一份代码以演示模式构建的管理面板，数据来自 web/src/mock。
# 用法：docs/scripts/build-all.sh <输出目录>
set -euo pipefail

out=$(realpath -m "${1:?usage: build-all.sh <out-dir>}")
repo=$(git rev-parse --show-toplevel)
work=$(mktemp -d)
trap 'rm -rf "$work"; git -C "$repo" worktree prune' EXIT

rm -rf "$out"
mkdir -p "$out"

build() { # build <源码根目录> <base> <版本名> <放到 out 下的哪个目录>
  local src=$1 base=$2 version=$3 dest=$4
  echo "::group::docs $version at $base"
  (cd "$src/docs" && pnpm install --frozen-lockfile && DOCS_BASE=$base DOCS_VERSION=$version pnpm build)
  mkdir -p "$out$dest"
  cp -R "$src/docs/.vitepress/dist/." "$out$dest"
  echo "::endgroup::"
  # 早于在线演示的版本没有演示模式
  [[ -f $src/web/.env.demo ]] || return 0
  echo "::group::demo $version at ${base}demo/"
  (cd "$src/web" && pnpm install --frozen-lockfile &&
    MADOUMAKI_BUILD_TAG=$(git -C "$src" describe --tags --exact-match HEAD 2>/dev/null || true) \
      MADOUMAKI_BUILD_COMMIT=$(git -C "$src" rev-parse HEAD) \
      MADOUMAKI_BUILD_COMMIT_TIME=$(TZ=UTC0 git -C "$src" show -s --date=format-local:%Y-%m-%dT%H:%M:%SZ --format=%cd HEAD) \
      MADOUMAKI_BUILD_DIRTY=false \
      pnpm exec vite build --mode demo --base "${base}demo/" --outDir "$out${dest}/demo" --emptyOutDir)
  echo "::endgroup::"
}

checkout() { # checkout <tag>，输出 worktree 路径
  local dir="$work/$1"
  git -C "$repo" worktree add --detach --quiet "$dir" "$1"
  echo "$dir"
}

# 每个小版本取最新的正式 tag（vX.Y.Z，不含 -rc 这类预发布），而且那个 tag 里得有文档站。
mapfile -t picked < <(
  git -C "$repo" tag -l 'v*' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V |
    awk -F. '{ minor = $1 "." $2; last[minor] = $0 } END { for (m in last) print last[m] }' | sort -V |
    while read -r tag; do
      if git -C "$repo" cat-file -e "$tag:docs/package.json" 2>/dev/null; then echo "$tag"; fi
    done
)

latest=""
entries=()
for tag in "${picked[@]}"; do
  minor=${tag%.*}
  dir=$(checkout "$tag")
  build "$dir" "/$minor/" "$minor" "/$minor"
  entries+=("{\"name\":\"$minor\",\"tag\":\"$tag\",\"path\":\"/$minor/\"}")
  latest=$tag
done

if [[ -n $latest ]]; then
  build "$work/$latest" "/" "${latest%.*}" ""
else
  build "$repo" "/" "dev" ""
fi
build "$repo" "/dev/" "dev" "/dev"

latest_json=null
[[ -n $latest ]] && latest_json="\"${latest%.*}\""
versions=$(IFS=,; echo "${entries[*]}")
# 新版本排在前面。
printf '{"latest":%s,"versions":[%s],"dev":"/dev/"}\n' "$latest_json" "$versions" |
  node -e 'const v=JSON.parse(require("fs").readFileSync(0,"utf8"));v.versions.reverse();process.stdout.write(JSON.stringify(v,null,2)+"\n")' >"$out/versions.json"
cat "$out/versions.json"
