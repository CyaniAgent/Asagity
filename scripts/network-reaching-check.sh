#!/usr/bin/env bash
# Asagity build-time network reachability check.
#
# Detects whether the build host is in mainland China and probes China mirror
# endpoints. Output is designed to be consumed directly by `docker buildx build`
# via --build-arg, or exported into the environment.
#
# Usage:
#   scripts/network-reaching-check.sh                     # human-readable report
#   scripts/network-reaching-check.sh --print-args        # --build-arg lines
#   scripts/network-reaching-check.sh --print-env         # KEY=value lines
#   scripts/network-reaching-check.sh --json              # machine-readable summary
#   ASAGITY_BUILD_REGION=CN scripts/network-reaching-check.sh --print-args
#
# Region override: ASAGITY_BUILD_REGION=auto|CN|official (or --region).

set -euo pipefail

TIMEOUT=5
REGION="${ASAGITY_BUILD_REGION:-auto}"
MODE="report"

GO_VERSION="1.27.4"
NODE_VERSION="26"

GOPROXY_OFFICIAL="https://proxy.golang.org,direct"
GOPROXY_CN="https://goproxy.cn,direct"
ALPINE_OFFICIAL="https://dl-cdn.alpinelinux.org/alpine"
ALPINE_CN="https://mirrors.aliyun.com/alpine"
NPM_OFFICIAL="https://registry.npmjs.org"
NPM_CN="https://registry.npmmirror.com"
NUGET_OFFICIAL="https://api.nuget.org/v3/index.json"
NUGET_CN="https://mirrors.huaweicloud.com/repository/nuget/v3/index.json"
DOCKER_MIRROR="docker.1ms.run"

usage() {
  cat <<'EOF'
Usage: network-reaching-check.sh [OPTIONS]

Options:
  --print-args      Print docker buildx --build-arg lines (stdout is machine-safe)
  --print-env       Print KEY=value lines for env export
  --json            Print a JSON summary
  --region VALUE    Override region: auto | CN | official
  --timeout SECONDS Curl timeout per probe (default: 5)
  -h, --help        Show this help

Region is detected from https://www.cloudflare.com/cdn-cgi/trace (loc=CN).
Set ASAGITY_BUILD_REGION to force a value without probing.
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --print-args) MODE="args"; shift ;;
    --print-env)  MODE="env"; shift ;;
    --json)       MODE="json"; shift ;;
    --region)
      REGION="${2:-}"; shift 2
      if [[ "${REGION}" != "auto" && "${REGION}" != "CN" && "${REGION}" != "official" ]]; then
        echo "invalid --region: ${REGION}" >&2; exit 2
      fi
      ;;
    --timeout)
      TIMEOUT="${2:-}"; shift 2
      if ! [[ "${TIMEOUT}" =~ ^[0-9]+$ ]] || [[ "${TIMEOUT}" -lt 1 ]]; then
        echo "invalid --timeout: ${TIMEOUT}" >&2; exit 2
      fi
      ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done

if ! command -v curl >/dev/null 2>&1; then
  echo "curl is required" >&2
  exit 1
fi

# --- region -----------------------------------------------------------------
if [[ "${REGION}" == "auto" ]]; then
  LOC="$(curl -fsS --max-time "${TIMEOUT}" https://www.cloudflare.com/cdn-cgi/trace 2>/dev/null \
    | sed -n 's/^loc=//p' || true)"
  if [[ "${LOC}" == "CN" ]]; then
    REGION="CN"
  else
    REGION="official"
  fi
fi

# --- probe helpers ----------------------------------------------------------
# Echo "ok|code" for an endpoint; expected codes are space-separated.
probe() {
  local url="$1" expected="$2" code
  code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time "${TIMEOUT}" "${url}" 2>/dev/null || echo '000')"
  if [[ " ${expected} " == *" ${code} "* ]]; then
    printf 'ok|%s\n' "${code}"
  else
    printf 'fail|%s\n' "${code}"
  fi
}

PROBES=(
  "goproxy|${GOPROXY_CN%%,direct}/github.com/golang-jwt/jwt/v5/@v/list|200"
  "alpine|${ALPINE_CN}/v3.24/main/x86_64/APKINDEX.tar.gz|200"
  "docker|https://${DOCKER_MIRROR}/v2/|200 401"
  "npm|${NPM_CN}/react|200"
  "nuget|${NUGET_CN}|200"
)

declare -A REACHABLE=()
declare -A CODE=()
declare -A CN_VALUE=(
  [goproxy]="${GOPROXY_CN}"
  [alpine]="${ALPINE_CN}"
  [npm]="${NPM_CN}"
  [nuget]="${NUGET_CN}"
)

for entry in "${PROBES[@]}"; do
  IFS='|' read -r name url expected <<<"${entry}"
  result="$(probe "${url}" "${expected}")"
  REACHABLE["${name}"]="${result%%|*}"
  CODE["${name}"]="${result##*|}"
done

# Docker base-image args are only emitted when the mirror registry responds.
CN_GO_BASE=""
CN_NODE_BASE=""
if [[ "${REACHABLE[docker]}" == "ok" ]]; then
  CN_GO_BASE="${DOCKER_MIRROR}/library/golang:${GO_VERSION}-alpine"
  CN_NODE_BASE="${DOCKER_MIRROR}/library/node:${NODE_VERSION}-alpine"
fi

# --- output -----------------------------------------------------------------
args=()
if [[ "${REGION}" == "CN" ]]; then
  args+=("--build-arg=MIRROR=cn")
  if [[ "${REACHABLE[goproxy]}" == "ok" ]]; then
    args+=("--build-arg=GOPROXY=${GOPROXY_CN}")
  fi
  if [[ "${REACHABLE[alpine]}" == "ok" ]]; then
    args+=("--build-arg=ALPINE_MIRROR=${ALPINE_CN}")
  fi
  if [[ "${REACHABLE[npm]}" == "ok" ]]; then
    args+=("--build-arg=NPM_REGISTRY=${NPM_CN}")
  fi
  if [[ "${REACHABLE[nuget]}" == "ok" ]]; then
    args+=("--build-arg=NUGET_SOURCE=${NUGET_CN}")
  fi
  if [[ -n "${CN_GO_BASE}" ]]; then
    args+=("--build-arg=GO_BASE_IMAGE=${CN_GO_BASE}")
  fi
  if [[ -n "${CN_NODE_BASE}" ]]; then
    args+=("--build-arg=NODE_BASE_IMAGE=${CN_NODE_BASE}")
  fi
fi

case "${MODE}" in
  args)
    if [[ ${#args[@]} -gt 0 ]]; then
      printf '%s\n' "${args[@]}"
    fi
    ;;
  env)
    if [[ "${REGION}" == "CN" ]]; then
      echo "MIRROR=cn"
      if [[ "${REACHABLE[goproxy]}" == "ok" ]]; then echo "GOPROXY=${GOPROXY_CN}"; fi
      if [[ "${REACHABLE[alpine]}" == "ok" ]]; then echo "ALPINE_MIRROR=${ALPINE_CN}"; fi
      if [[ "${REACHABLE[npm]}" == "ok" ]]; then echo "NPM_REGISTRY=${NPM_CN}"; fi
      if [[ "${REACHABLE[nuget]}" == "ok" ]]; then echo "NUGET_SOURCE=${NUGET_CN}"; fi
      if [[ -n "${CN_GO_BASE}" ]]; then echo "GO_BASE_IMAGE=${CN_GO_BASE}"; fi
      if [[ -n "${CN_NODE_BASE}" ]]; then echo "NODE_BASE_IMAGE=${CN_NODE_BASE}"; fi
    fi
    ;;
  json)
    printf '{"region":"%s","goproxy":{"reachable":%s,"code":"%s"},"alpine":{"reachable":%s,"code":"%s"},"docker":{"reachable":%s,"code":"%s"},"npm":{"reachable":%s,"code":"%s"},"nuget":{"reachable":%s,"code":"%s"}}\n' \
      "${REGION}" \
      "$([[ "${REACHABLE[goproxy]}" == "ok" ]] && echo true || echo false)" "${CODE[goproxy]}" \
      "$([[ "${REACHABLE[alpine]}" == "ok" ]] && echo true || echo false)" "${CODE[alpine]}" \
      "$([[ "${REACHABLE[docker]}" == "ok" ]] && echo true || echo false)" "${CODE[docker]}" \
      "$([[ "${REACHABLE[npm]}" == "ok" ]] && echo true || echo false)" "${CODE[npm]}" \
      "$([[ "${REACHABLE[nuget]}" == "ok" ]] && echo true || echo false)" "${CODE[nuget]}"
    ;;
  report)
    echo "region      : ${REGION}"
    echo "goproxy.cn  : ${REACHABLE[goproxy]} (HTTP ${CODE[goproxy]})"
    echo "alpine CN   : ${REACHABLE[alpine]} (HTTP ${CODE[alpine]})"
    echo "docker 1ms  : ${REACHABLE[docker]} (HTTP ${CODE[docker]})"
    echo "npmmirror   : ${REACHABLE[npm]} (HTTP ${CODE[npm]})"
    echo "nuget CN    : ${REACHABLE[nuget]} (HTTP ${CODE[nuget]})"
    echo
    if [[ ${#args[@]} -eq 0 ]]; then
      echo "No mirror overrides emitted; official sources will be used."
    else
      echo "Build args:"
      printf '  %s\n' "${args[@]}"
    fi
    ;;
esac
