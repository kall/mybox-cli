#!/bin/sh
# mybox-cli 설치 스크립트 (Linux, macOS).
# 릴리즈 압축 파일을 푼 디렉터리에서 실행한다: ./install.sh
# 실행 파일을 사용자 디렉터리에 복사하고, 에이전트 skill을 설치한다.
# 관리자 권한이 필요 없다. 다시 실행하면 새 버전으로 바꾼다.
set -eu

usage() {
	cat <<'USAGE'
사용법: ./install.sh [--dir 디렉터리] [--no-skill]

  --dir 디렉터리  실행 파일을 설치할 디렉터리
                  (기본: $MYBOX_CLI_INSTALL_DIR, 없으면 ~/.local/bin)
  --no-skill      mybox-cli skill install을 실행하지 않는다
  -h, --help      이 도움말
USAGE
}

dir="${MYBOX_CLI_INSTALL_DIR:-$HOME/.local/bin}"
skill=1
while [ $# -gt 0 ]; do
	case "$1" in
	--dir)
		[ $# -ge 2 ] || { echo "오류: --dir에 디렉터리가 필요하다" >&2; exit 1; }
		dir="$2"
		shift 2
		;;
	--dir=*)
		dir="${1#--dir=}"
		shift
		;;
	--no-skill)
		skill=0
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		echo "오류: 알 수 없는 옵션: $1" >&2
		usage >&2
		exit 1
		;;
	esac
done

src_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
src="$src_dir/mybox-cli"
if [ ! -f "$src" ]; then
	echo "오류: $src 이 없다. 압축을 푼 디렉터리의 install.sh를 실행한다." >&2
	exit 1
fi

mkdir -p -- "$dir"
dest="$dir/mybox-cli"
# 같은 디렉터리의 임시 파일에 복사한 뒤 이름을 바꾼다. 실행 중인 mybox-cli가 있어도 안전하게 바뀐다.
tmp="$dir/.mybox-cli.install.$$"
trap 'rm -f -- "$tmp"' EXIT
cp -- "$src" "$tmp"
chmod 0755 "$tmp"
mv -f -- "$tmp" "$dest"
trap - EXIT

# macOS: 서명하지 않은 실행 파일이라 브라우저로 받으면 Gatekeeper가 막는다.
if [ "$(uname -s)" = "Darwin" ]; then
	xattr -d com.apple.quarantine "$dest" 2>/dev/null || true
fi

echo "설치: $dest"
"$dest" version

if [ "$skill" -eq 1 ]; then
	if ! "$dest" skill install; then
		echo "경고: skill 설치에 실패했다. 위 오류를 확인하고 'mybox-cli skill install'을 다시 실행한다." >&2
	fi
fi

case ":$PATH:" in
*":$dir:"*) ;;
*)
	echo
	echo "안내: $dir 이 PATH에 없다. 셸 설정 파일(~/.bashrc, ~/.zshrc 등)에 다음 줄을 더한다."
	echo "  export PATH=\"$dir:\$PATH\""
	;;
esac

echo
echo "다음 단계: 사람이 한 번 토큰을 저장한다."
echo "  1. MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리에서 토큰을 발급한다."
echo "  2. mybox-cli auth login --token-stdin --expires-in 90d"
echo "     토큰을 붙여 넣고 Enter, Ctrl+D를 누른다."
