# mybox-cli 설치 스크립트 (Windows).
# 릴리즈 압축 파일을 푼 디렉터리에서 실행한다: .\install.ps1
# 실행 정책 때문에 실행되지 않으면 install.cmd를 실행한다.
# 실행 파일을 사용자 디렉터리에 복사하고, 사용자 PATH에 더하고, 에이전트 skill을 설치한다.
# 관리자 권한이 필요 없다. 다시 실행하면 새 버전으로 바꾼다.
# 이 파일은 UTF-8 BOM으로 저장한다. Windows PowerShell 5.1은 BOM이 없으면 한글을 잘못 읽는다.
param(
    # 실행 파일을 설치할 디렉터리 (기본: $env:MYBOX_CLI_INSTALL_DIR, 없으면 %LOCALAPPDATA%\Programs\mybox-cli)
    [string]$Dir,
    # mybox-cli skill install을 실행하지 않는다
    [switch]$NoSkill,
    # 사용자 PATH를 바꾸지 않는다
    [switch]$NoPath
)

$ErrorActionPreference = 'Stop'

function Fail([string]$Message) {
    $Host.UI.WriteErrorLine("오류: $Message")
    exit 1
}

if (-not $Dir) {
    if ($env:MYBOX_CLI_INSTALL_DIR) {
        $Dir = $env:MYBOX_CLI_INSTALL_DIR
    } elseif ($env:LOCALAPPDATA) {
        $Dir = Join-Path $env:LOCALAPPDATA 'Programs\mybox-cli'
    } else {
        Fail 'LOCALAPPDATA 환경 변수가 없다. -Dir로 설치 디렉터리를 준다.'
    }
}

$src = Join-Path $PSScriptRoot 'mybox-cli.exe'
if (-not (Test-Path -LiteralPath $src -PathType Leaf)) {
    Fail "$src 이 없다. 압축을 푼 디렉터리의 install.ps1을 실행한다."
}

New-Item -ItemType Directory -Force -Path $Dir | Out-Null
$Dir = (Resolve-Path -LiteralPath $Dir).Path
$dest = Join-Path $Dir 'mybox-cli.exe'
try {
    Copy-Item -LiteralPath $src -Destination $dest -Force
} catch {
    Fail "복사하지 못했다: $dest. 실행 중인 mybox-cli가 있으면 끝내고 다시 실행한다. ($($_.Exception.Message))"
}
# 인터넷에서 받은 파일 표시를 지운다. 지우지 않으면 SmartScreen이 실행을 막을 수 있다.
# PowerShell 5.1(Desktop)은 Windows 전용이고, 7 이상은 $IsWindows로 판단한다.
if ($PSVersionTable.PSEdition -eq 'Desktop' -or $IsWindows) { Unblock-File -LiteralPath $dest }

Write-Host "설치: $dest"
& $dest version
if ($LASTEXITCODE -ne 0) {
    Fail "설치한 mybox-cli가 실행되지 않는다 (종료 코드 $LASTEXITCODE)."
}

if (-not $NoSkill) {
    & $dest skill install
    if ($LASTEXITCODE -ne 0) {
        Write-Warning "skill 설치에 실패했다. 위 오류를 확인하고 'mybox-cli skill install'을 다시 실행한다."
    }
}

if (-not $NoPath) {
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $parts = @()
    if ($userPath) { $parts = $userPath -split ';' | Where-Object { $_ } }
    if ($parts -notcontains $Dir) {
        [Environment]::SetEnvironmentVariable('Path', (($parts + $Dir) -join ';'), 'User')
        Write-Host ""
        Write-Host "사용자 PATH에 $Dir 을 더했다. 새 터미널을 열면 적용된다."
    }
}

Write-Host ""
Write-Host "다음 단계: 사람이 한 번 토큰을 저장한다."
Write-Host "  1. MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리에서 토큰을 발급한다."
Write-Host "  2. mybox-cli auth login --token-stdin --expires-in 90d"
Write-Host "     토큰을 붙여 넣고 Enter, Ctrl+Z, Enter를 누른다."
