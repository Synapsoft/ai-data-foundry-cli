<h1 align="center">aidf</h1>

<p align="center">
  <strong>문서를 깔끔한 Markdown과 JSON으로. 터미널에서도, AI 에이전트에서도.</strong><br>
  <a href="https://synapfoundry.ai">AI Data Foundry</a>의 CLI이자 MCP 서버입니다.
</p>

<p align="center">
  <a href="https://github.com/Synapsoft/ai-data-foundry-cli/releases"><img alt="Latest release" src="https://img.shields.io/github/v/release/Synapsoft/ai-data-foundry-cli"></a>
  <a href="https://github.com/Synapsoft/ai-data-foundry-cli/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/Synapsoft/ai-data-foundry-cli/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  <a href="https://synapfoundry.ai">웹사이트</a> ·
  <a href="#빠른-시작">빠른 시작</a> ·
  <a href="docs/install/README.md">설치 안내(영어)</a> ·
  <a href="docs/cli.md">CLI 레퍼런스(영어)</a> ·
  <a href="docs/mcp.md">MCP 레퍼런스(영어)</a> ·
  <a href="https://github.com/Synapsoft/ai-data-foundry-cli/issues">Issues</a>
</p>

<p align="center"><a href="README.md">English</a> | <strong>한국어</strong></p>

<p align="center">
  <img src="docs/assets/demo.svg" alt="터미널에서 aidf 사용: 로그인, 프로젝트 목록, 기본 프로젝트 저장, contract.pdf를 Markdown으로 파싱, --json으로 다시 실행해도 다시 업로드하지 않음" width="860">
</p>

> 이 문서는 [README.md](README.md)의 한국어판입니다. `docs/` 아래 상세 문서는 영어로만 관리합니다.

## aidf란?

`aidf`는 내 컴퓨터와 AI 에이전트를 문서 처리 서비스 [AI Data Foundry](https://synapfoundry.ai)(AIDF)에 연결하는 실행 파일 하나입니다.
PDF 같은 문서를 넘기면 Markdown, JSON, XML, 페이지 이미지가 로컬 파일로 돌아옵니다.
같은 실행 파일이 사람에게는 CLI, 코딩 에이전트에게는 플러그인 스킬, 채팅 클라이언트에게는 MCP 서버가 됩니다.

- **문서를 넣으면 파일이 나옵니다.** `aidf parse contract.pdf` 한 번으로 업로드, 실행, 대기, 결과 저장까지 끝납니다.
  이미 올린 파일은 다시 업로드하지 않습니다.
- **에이전트용으로 만들었습니다.** 명령마다 `--json` 출력과 정해진 종료 코드가 있고, 플러그인이 Claude Code와 Codex에 사용법을 알려 줍니다.
  `aidf mcp`는 Claude Desktop, Cursor 같은 MCP 클라이언트에 도구 33개를 제공합니다.
- **워크플로우를 YAML로.** 프로젝트 워크플로우를 스펙 파일로 읽고 고치고, 운영 문서에 영향 없이 파일 하나로 시험 실행하고, 단계별 결과를 확인합니다.
- **키는 내 손에만.** API 키는 `aidf login` 프롬프트에 한 번만 입력합니다. 에이전트는 저장된 키를 읽는 `aidf`나 `aidf mcp`를 실행하므로
  키가 대화나 MCP 설정에 들어가지 않습니다.

## 빠른 시작

[AIDF](https://synapfoundry.ai) 계정과 API 키가 필요합니다. 키 사용자에게 대상 프로젝트 권한이 있어야 합니다.
문서를 올리고 실행하려면 **모든 데이터 접근**, 워크플로우를 바꾸려면 **플로우 편집 및 실행** 권한이 필요합니다.

**1. 플러그인 설치** (Claude Code 또는 Codex)

```sh
# Claude Code
claude plugin marketplace add https://github.com/Synapsoft/ai-data-foundry-cli.git
claude plugin install aidf@synap-aidf

# Codex CLI
codex plugin marketplace add https://github.com/Synapsoft/ai-data-foundry-cli.git --ref releases
codex plugin add aidf@synap-aidf
```

**2. 플러그인으로 CLI 설치.** 새 세션에서 에이전트에게 요청합니다.

```
aidf 설치하고 쓸 준비 해줘
```

에이전트가 OS에 맞는 실행 파일을 내려받아 체크섬을 확인하고 PATH에 설치합니다.
그다음 로그인은 **직접 터미널에서** 합니다. 에이전트가 키를 볼 일이 없습니다.

```sh
aidf login                      # 프롬프트에 API 키 붙여넣기(입력값 숨김)
aidf config set project <id>    # 프로젝트가 여럿이거나 멤버로 참여한 프로젝트일 때 필요
```

**3. 연결 확인.** 에이전트에게 요청합니다.

```
AIDF 프로젝트 목록 보여줘
```

목록이 나오면 준비가 끝났습니다. "~/Documents/계약서.pdf를 AIDF로 파싱해줘"처럼 요청하면 됩니다.
목록이 나오지 않으면 [문제 해결](#문제-해결)을 봅니다.

Claude Desktop이나 Cursor를 쓴다면 MCP 서버를 등록합니다. [지원 에이전트](#지원-에이전트)를 참고하세요.

## 지원 에이전트

| 에이전트 | 권장 연결 | 안내 (영어) |
|---|---|---|
| Claude Code | 플러그인(스킬), 필요하면 MCP도 | [claude-code.md](docs/install/claude-code.md) |
| Codex CLI | 플러그인(스킬), 필요하면 MCP도 | [codex.md](docs/install/codex.md) |
| Claude Desktop · Code 탭 | Claude Code와 같음 | [claude-code.md](docs/install/claude-code.md) |
| Claude Desktop · Chat, Cowork | MCP 서버 | [claude-desktop.md](docs/install/claude-desktop.md) |
| Cursor | MCP 서버 | [cursor.md](docs/install/cursor.md) |
| 그 밖의 stdio MCP 클라이언트 | MCP 서버 | [other-clients.md](docs/install/other-clients.md) |

셸을 실행하는 에이전트는 플러그인을 씁니다. 스킬이 `aidf` 호출 방법을 알려 주고, 에이전트는 `--json` 출력과 종료 코드를 읽습니다.
나머지 클라이언트는 같은 기능을 MCP 도구로 부릅니다. Claude Desktop의 Cowork는 셸 명령을 별도 Linux VM에서 실행하는데,
그 VM에는 이 컴퓨터의 `aidf`와 로그인이 없습니다. 그래서 Cowork도 Chat처럼 MCP 서버를 씁니다.
차이는 [Choosing what to connect(영어)](docs/install/README.md#choosing-what-to-connect)에 있습니다.

### 플러그인 없이 쓰기

같은 스킬이 실행 파일에도 들어 있습니다. CLI를 설치하고([설치](#설치)) `aidf skill install`을 실행하면
`~/.claude/skills/aidf`(Claude Code)와 `~/.agents/skills/aidf`(Codex)에 복사됩니다.
플러그인과 `aidf skill install` 중 하나만 쓰세요. 둘 다 설치하면 같은 스킬이 두 번 보입니다.

## 기능

**문서 파싱**

```sh
aidf parse 계약서.pdf --output md            # 파일 하나 → 계약서.md
aidf parse ./inbox --dest out --output json  # 폴더 전체, 4개씩 동시에
aidf submit big.pdf && aidf wait <uuid>      # 지금 시작하고 나중에 받기
```

`--output`은 `md`, `json`, `xml`, `images`, `zip`, `all` 중 하나입니다. 결과는 로컬 파일로 저장되고,
종료 코드가 성공·실패·검수 대기를 구분하므로 스크립트와 에이전트가 결과에 따라 다음 동작을 고를 수 있습니다.

**워크플로우 수정과 시험 실행**

```sh
aidf flow describe > flow.yaml               # 활성 워크플로우를 스펙으로
aidf flow apply flow.yaml --dry-run          # 변경 검증만, 저장하지 않음
aidf flow test --active sample.pdf           # 파일 하나로 시험 실행, 운영 문서는 그대로
aidf flow trace <flowId> <traceId> --nodes   # 단계별 결과
```

**MCP 도구 33개**

`aidf mcp`는 stdio 서버입니다. `aidf login`으로 저장한 키와 설정을 그대로 읽습니다.

<details>
<summary>도구 목록</summary>

| 용도 | 도구 |
|---|---|
| 문서 파싱 | `list_projects`, `parse_file`, `check_result` |
| 문서·폴더 관리 | `list_documents`, `move_document`, `set_document_category`, `list_folders`, `create_folder`, `create_folder_path`, `move_folder`, `delete_folder`, `download_zip` |
| 카테고리 | `list_categories`, `create_category` |
| 실행 제어 | `run_documents`, `stop_all`, `resume_all`, `list_runs` |
| 워크플로우 조회·수정 | `list_flows`, `get_active_flow`, `set_active_flow`, `describe_flow`, `list_stages`, `apply_flow_spec`, `create_flow_from_spec` |
| 시험 실행·실행 기록 | `test_run`, `test_run_status`, `stop_test_run`, `list_traces`, `get_trace`, `get_trace_nodes`, `list_node_outputs`, `download_node_output` |

도구별 인자와 워크플로우 스펙은 [MCP 레퍼런스(영어)](docs/mcp.md)에 있습니다.

</details>

폴더, 카테고리, 검수 배정, 웹훅 등 나머지 명령은 [CLI 레퍼런스(영어)](docs/cli.md)에 있습니다.
검수 배정, 웹훅 이력 같은 일부 명령은 프로젝트 관리자만 쓸 수 있습니다.

## 동작 방식

```mermaid
flowchart LR
    you["사용자<br>(터미널)"] -->|aidf parse| bin
    agent["Claude Code · Codex<br>(플러그인 스킬)"] -->|runs aidf| bin
    chat["Claude Desktop · Cursor<br>(MCP 클라이언트)"] -->|stdio| mcp["aidf mcp"]
    mcp --- bin["aidf 실행 파일<br>aidf login 의 키 사용"]
    bin -->|HTTPS, API 키| aidf[("AI Data Foundry")]
    aidf -->|Markdown · JSON · XML · 이미지| files["로컬 파일"]
```

1. `aidf`가 파일을 AIDF 프로젝트에 올리고 프로젝트의 활성 워크플로우를 실행합니다.
2. AIDF가 클라우드에서 처리합니다. `aidf`는 끝날 때까지 기다렸다가 결과를 내려받습니다.
3. 결과는 로컬 파일로 저장됩니다. `aidf`는 올린 파일을 기억하므로 다음 실행에서 같은 파일을 다시 올리지 않습니다.

CLI와 MCP 서버는 같은 실행 파일이고 설정도 하나라서 둘을 함께 써도 됩니다.

## 설치

빠른 시작은 에이전트로 CLI를 설치합니다. 다른 방법도 있습니다.

| 방법 | 명령 |
|---|---|
| 코딩 에이전트에게 맡기기 | `https://synapfoundry.ai/static/mcp/install.md 읽고 aidf CLI 설치 진행해줘` |
| Go 1.26 이상 | `go install github.com/Synapsoft/ai-data-foundry-cli/cmd/aidf@latest` |
| 직접 받기 | [GitHub Releases](https://github.com/Synapsoft/ai-data-foundry-cli/releases) · [수동 설치 절차(영어)](docs/cli.md#installation) |

macOS, Linux, Windows(amd64·arm64)용 단일 실행 파일입니다.
에이전트 요청에 클라이언트 이름을 붙이면 MCP 등록까지 합니다. 예: "설치하고 Claude Desktop에 MCP로 등록해줘".
기존 `adf-mcp` 설치도 같은 요청으로 전환됩니다. 설치 지시서는 영어지만 에이전트는 요청한 언어로 안내합니다.

`aidf update`는 실행 파일을 최신 릴리스로 바꿉니다. 플러그인을 쓴다면 플러그인도 함께 업데이트하세요.
이전 버전의 스킬은 지금 CLI에 없는 플래그를 쓸 수 있습니다. 방법은 [클라이언트별 안내(영어)](docs/install/README.md)에 있습니다.

## 설정

CLI와 MCP 서버는 같은 설정을 씁니다. 환경변수가 저장된 값보다 우선합니다.

| 무엇 | 저장 | 환경변수 |
|---|---|---|
| API 키 | `aidf login`(OS 키링, 키링이 없으면 권한 0600 파일) | `AIDF_API_KEY` |
| 서버 주소 | `aidf config set base_url <주소>` | `AIDF_BASE_URL` |
| 기본 프로젝트 | `aidf config set project <id>` | `AIDF_DEFAULT_PROJECT_ID` |

`aidf projects`는 키 사용자가 소유한 프로젝트를 보여 줍니다. 소유한 프로젝트가 하나뿐이면 그 프로젝트를 기본으로 씁니다.
다른 설정 항목은 [docs/mcp.md](docs/mcp.md#configuration)와 [docs/cli.md](docs/cli.md#configuration-precedence)에 있습니다.

## 알아 둘 점

- **키는 그 사용자로 동작합니다.** CLI나 MCP에 연결한 에이전트는 그 사용자가 프로젝트에서 할 수 있는 일을 모두 할 수 있습니다.
  문서 업로드·삭제, 워크플로우 변경, 실행 같은 일입니다. 공용 PC에서는 사용 후 `aidf logout`을 실행합니다.
- **실행하면 크레딧이 듭니다.** 문서를 실행하거나 시험 실행하면 웹에서 실행할 때와 마찬가지로 크레딧이 차감됩니다.
- **기본값은 안전한 쪽입니다.** `apply_flow_spec`은 `dry_run`을 끄지 않으면 변경 사항을 미리 보여 주기만 합니다.
  `resume_all`은 미처리 문서를 실행하고 프로젝트의 자동 실행을 켭니다. 선택한 문서만 실행하려면 `run_documents`를 씁니다. `stop_all`은 자동 실행을 끕니다.
- **업데이트 확인.** MCP 서버는 시작할 때 `https://synapfoundry.ai/static/mcp/latest.json`을 한 번 조회하고, 새 버전이 있으면 도구 응답의
  `update_notice`에 표시합니다. CLI 명령은 하루에 한 번 조회해 stderr로 안내합니다. 끄려면 `AIDF_UPDATE_CHECK=false`를 설정합니다.
- **사용 통계는 수집하지 않습니다.** AIDF 요청과 배포 미러 요청(업데이트 확인, 바이너리 다운로드)의 User-Agent에는
  `aidf/<버전> (<OS>/<아키텍처>; cli|mcp)`가 들어갑니다.

## 문제 해결

CLI와 MCP의 메시지는 영어로 나옵니다.

| 증상 | 조치 |
|---|---|
| API 키가 없다는 오류 (종료 코드 3) | `aidf login`을 실행합니다. GUI 클라이언트만 키를 못 읽으면 MCP 등록의 `env`에 `AIDF_API_KEY`를 넣습니다 |
| AIDF 인증 실패(401) | 키가 지금 `base_url`의 서버에서 발급한 것인지 확인합니다(`aidf config list`). 서버를 바꿨으면 다시 `aidf login`을 실행합니다 |
| MCP 서버가 연결되지 않음 | MCP 설정의 `command`에 `aidf`의 절대 경로를, `args`에 `mcp`를 지정했는지 확인합니다. GUI 클라이언트는 셸의 PATH를 물려받지 않습니다 |
| 실행했는데 활성 플로우가 없다는 오류 | `aidf flow active`로 확인하고, 없으면 `aidf flow use parse`로 만듭니다 |
| macOS "확인되지 않은 개발자" | `xattr -d com.apple.quarantine <aidf 경로>` |

클라이언트별 확인 방법은 각 [설치 안내](docs/install/README.md)의 "Verify" 절에, 설치 중 문제는 [설치 지시서](packaging/install.md)의 Appendix B에 있습니다.

## 문서 (영어)

- [docs/install/](docs/install/README.md): 클라이언트별 설치·연결·업데이트
- [docs/cli.md](docs/cli.md): `aidf` 명령·플래그·종료 코드·출력 형식
- [docs/mcp.md](docs/mcp.md): `aidf mcp` 도구·워크플로우 스펙·사용 시 주의
- [docs/plugins.md](docs/plugins.md): 플러그인 패키징과 검증(관리자용)
- [packaging/install.md](packaging/install.md): 에이전트가 따라 하는 설치 지시서(배포 미러에 그대로 게시)
- [CONCEPTS.md](CONCEPTS.md): 도메인 용어

## 커뮤니티와 지원

- **버그 제보·기능 요청:** [GitHub Issues](https://github.com/Synapsoft/ai-data-foundry-cli/issues)
- **제품 의견:** [피드백 폼](https://form.synapoffice.com/r/efa_61)
- **보안:** 취약점은 공개 이슈가 아니라 [SECURITY.md](SECURITY.md)에 적힌 방법으로 비공개 제보해 주세요
- **기여:** [CONTRIBUTING.md](CONTRIBUTING.md)(영어)를 참고하세요

## 개발

빌드와 검사 방법, 저장소 구조, 릴리스 절차는 [README.md의 Development 절](README.md#development)을 봅니다.

## 라이선스

[Apache License 2.0](LICENSE). Copyright 2026 Synapsoft Corp.
