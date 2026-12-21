# LLM Hub

**Ultra-lightweight local LLM free-tier gateway, quota router & Mario-inspired arcade console (~12 MB RAM, pure Go stdlib + native macOS App).**

**超轻量本地大模型免费额度聚能网关与马里奥街机控制台（纯 Go 零 CGO，常驻仅 ~12 MB 内存，原生 macOS `.dmg` 拖拽即用）。**

[![Go 1.22+](https://img.shields.io/badge/Go-1.22%2B-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![macOS Native App](https://img.shields.io/badge/macOS-Apple%20Silicon%20%7C%20DMG-F59E0B?style=flat-square&logo=apple&logoColor=white)](#installation--安装方式)
[![Windows x64](https://img.shields.io/badge/Windows-x64%20ZIP-0078D6?style=flat-square&logo=windows&logoColor=white)](#option-2-windows-x64-zip--zero-install)
[![RAM ~12MB](https://img.shields.io/badge/Memory-~12MB%20RSS-22C55E?style=flat-square)](#architecture--架构一览)
[![License: MIT](https://img.shields.io/badge/License-MIT-3B82F6?style=flat-square)](LICENSE)

---

## Screenshots / 界面预览

<p align="center">
  <img src="screenshots/dashboard-day.png" alt="LLM Hub Daylight Mario Kingdom Dashboard" width="100%" />
</p>

| 🌙 地下城堡暗夜模式 (Underground Dark Mode) | ✨ 街机启动 & 雷达扫描动效 (Arcade Coin Splash) |
| :---: | :---: |
| ![Underground Dark Mode](screenshots/dashboard-dark.png) | ![Arcade Coin Splash](screenshots/arcade-splash.png) |

| 📡 免费额度雷达 & 懒人开张 (Free-Tier Radar) | ⭐ T1 / T2 / T3 模型池 & 3 步体检 (Tiered Pool) |
| :---: | :---: |
| ![Free-Tier Radar](screenshots/free-radar.png) | ![Tiered Model Pool](screenshots/model-pool.png) |

<p align="center">
  <strong>🎮 摸鱼冲刺 · 踩扁 429 小关 (Coin Rush Mini-Stage)</strong><br/>
  <img src="screenshots/coin-rush.png" alt="Coin Rush Mini-Stage" width="76%" />
</p>

---

## Why LLM Hub? / 为什么做它？

Running autonomous AI coding agents, CLI tools, and IDE assistants burns through hundreds of millions of tokens quickly. Meanwhile, many legitimate global & domestic providers offer generous **daily free tiers**, plus you may already run local **Ollama / LM Studio / llama.cpp** servers.

**LLM Hub** aggregates all of them behind **one unchanging local endpoint** (`http://127.0.0.1:8790/v1`) and exposes virtual tiered models (`tier-t1`, `tier-t2`, `tier-t3`, `tier-auto`) so every client (Claude Code, Cursor, Aider, OpenAI SDK, Anthropic SDK, custom AI agents) shares one unified quota pool without stepping on each other's rate limits.

### Key Highlights / 核心亮点

- **Tiered Capability Routing (`T1 / T2 / T3 / Auto`)**：
  - `tier-t1` (**无敌星池**): Strong reasoning & planning models.
  - `tier-t2` (**超级蘑菇池**): Reliable structured tool-calling workers.
  - `tier-t3` (**金币体力池**): Fast zero-cost & local models (Ollama / LM Studio / llama.cpp with concurrency caps like `max_concurrency: 1`).
  - `tier-auto`: Automatically routes tool-bearing requests to `T2 -> T1` and plain chat/summaries to `T3 -> T2`.
- **Dual Protocol Bridge (OpenAI + Anthropic)**：
  - Native `/v1/chat/completions` (SSE streaming & non-streaming, preserving `tools`, `tool_calls`, `reasoning_content`).
  - `/v1/messages` Anthropic Messages endpoint with **automatic bidirectional Anthropic ↔ OpenAI translation**, letting Anthropic-only clients use free OpenAI-compatible models seamlessly!
- **Quota-Aware Circuit Breaker, Lifetime Budget Guard & Expiry-First Boost**：
  - Tracks per-provider RPM, RPD, TPD, and concurrency limits across `UTC` and `Asia/Shanghai` timezones, sleeping exhausted daily quotas until midnight reset.
  - **Lifetime Budget Hard Lock (`防扣费锁`)**: Supports non-resetting `total_token_limit` / `total_req_limit` caps and `budget_guard` hard locks on prepaid credit depletion (e.g. Ant Digital MaaS TokenPlan), preventing surprise post-paid billing when bonus credits hit zero.
  - **Timed Promo Expiry & Expiry-First Boost (`临期优先冲刺`)**: Automatically prioritizes free promo credits expiring within 72 hours (e.g. weekend token drops) so they are consumed first, and hard-locks nodes immediately upon expiration.
  - **Strict Zero-Cost Gate (`WORLD 0-¥`)**: One-click lock preventing any request from ever falling back into paid nodes.
- **Global Free-Tier Radar, Promo Intel Board & Lazy Onboarding**：
  - Auto-detects macOS / Windows system proxy on launch and live-fetches OpenRouter `$0` `:free` models.
  - Built-in **Live Free-Token Intel Board & AI Self-Parser (`免费 Token 情报板 · 活体自解析`)**: Paste any free-token post/chat snippet to auto-extract vendor, Base URL, quota, expiration, and billing risks via in-pool free models (with local regex fallback), then onboard with 1-click `budget_guard` / `expires_at` presets. Also supports custom JSON feed subscription (`promo_feed_url`).
  - Built-in templates & live latency pings for OpenRouter, Google AI Studio (Gemini Free), Groq, Cerebras, GitHub Models, NVIDIA NIM, ModelScope, SiliconFlow, **Ant Digital MaaS (TokenPlan)**, BigModel / ZCode (`GLM-5.4` & Flash), and local Ollama/llama.cpp.
  - **Universal Local Scanner**: 1-click scan of local Ollama, LM Studio, llama.cpp/vLLM, shell env keys, and GitHub CLI.
  - **Magic Paste**: Paste any API key (`sk-or-v1-...`, `AIza...`, `gsk_...`, `ms-...`, `nvapi-...`), `.env`, or `curl` snippet (including `maas-api.antdigital.com` auto-guarded) to auto-detect vendor & batch-add multi-tier presets.
  - **4-Step Smoke Test (`4步体检`)**: Automatically verifies connectivity/TTFT, real structured `tool_calls`, baseline safety tone, and **anti-quantization / strict-JSON IQ sanity** to flag silently degraded endpoints.
- **Playful Mario Arcade Console (0% Idle CPU)**：
  - Daylight Kingdom / Underground Castle dark mode, custom 16x16 pixel SVG icons, offline pixel Chinese & arcade fonts, pure Web Audio 8-bit chiptune SFX, real-time SSE warp-pipe pulses, expandable failover traces, 10 real-data achievements, and a **Coin Rush (`摸鱼冲刺`)** mini-stage for unwinding while agents run.

---

## Architecture / 架构一览

```mermaid
flowchart LR
  subgraph CLIENTS["Your Local AI Clients (Fixed Local Endpoint)"]
    C1["Claude Code / Aider / Agents\n(sk-claude / sk-aider)"]
    C2["Cursor / IDE / Chat Apps\n(sk-cursor / X-Client-App)"]
  end

  subgraph HUB["LLM Hub Local Gateway (~12 MB RAM · Pure Go)"]
    API["/v1/chat/completions & /v1/messages\n(SSE Stream + Anthropic↔OpenAI Bridge)"]
    RTR["Tier Router & Quota Engine\ntier-t1 / tier-t2 / tier-t3 / tier-auto\nRPM · RPD · Midnight Reset · Breaker"]
    RAD["Free Radar + 3-Step Probe\nOpenRouter :free · Local Scanner · Magic Paste"]
    API --> RTR
    RAD -.-> RTR
  end

  subgraph UP["Upstream Free & Local Pool"]
    U1["OpenRouter :free / Gemini Free / GitHub Models"]
    U2["Groq / Cerebras / NVIDIA NIM / ModelScope / SiliconFlow"]
    U3["Local Ollama / LM Studio / llama.cpp (1P Cap)"]
  end

  C1 & C2 --> API
  RTR --> U1 & U2 & U3
```

---

## Installation / 安装方式

### Option 1: macOS Native App (`.dmg` — Recommended)

1. Download **`LLM-Hub-v1.2.0-macos-arm64.dmg`** from [GitHub Releases](https://github.com/IceByte0X/llm-hub/releases/latest).
2. Double-click the `.dmg` and drag **`LLM Hub.app`** into **`Applications`**.
3. First launch (ad-hoc signed open-source build): right-click `LLM Hub.app` → **Open**, or run:
   ```bash
   xattr -cr "/Applications/LLM Hub.app"
   ```
4. Closing the window keeps the ~12 MB daemon running in the background; click the Menu Bar `¥ Hub` status item to view live savings, toggle LaunchAgent auto-start, or quit completely.

### Option 2: Windows x64 (`.zip` — Zero Install)

1. Download **`LLM-Hub-v1.2.0-windows-amd64.zip`** from [GitHub Releases](https://github.com/IceByte0X/llm-hub/releases/latest) and extract it.
2. Double-click **`Start-LLM-Hub.bat`** (or **`Start-LLM-Hub-Silent.vbs`** for silent background mode without a console window) — it automatically launches the gateway, detects your Windows system proxy, and opens the arcade console at `http://127.0.0.1:8790`.

### Option 3: Headless Binary (`llm-hubd` for macOS / Linux)

Download `llm-hubd-v1.2.0-macos-arm64.tar.gz` or `llm-hubd-v1.2.0-linux-amd64.tar.gz` from [Releases](https://github.com/IceByte0X/llm-hub/releases/latest):

```bash
tar -xzf llm-hubd-v1.2.0-*.tar.gz
./llm-hubd
# Opens http://127.0.0.1:8790 (auto-falls back to 8791+ if port is busy)
```

### Option 4: Build from Source

```bash
git clone https://github.com/IceByte0X/llm-hub.git
cd llm-hub

# Run tests
go test -race ./...

# Run headless daemon directly
go run ./cmd/llm-hubd

# Or build native macOS App & DMG (requires Xcode Command Line Tools)
./macos/build-dmg.sh
```

---

## Quick Connect / 快速接入

> Note: If port `8790` is occupied on your machine, `llm-hubd` automatically binds `8791+` and displays the live port in the UI and `runtime.json`.

### OpenAI-Compatible Clients (Cursor, Aider, OpenAI SDK, Chat Apps)

```bash
curl http://127.0.0.1:8790/v1/chat/completions \
  -H "Authorization: Bearer sk-cursor" \
  -H "Content-Type: application/json" \
  -d '{"model":"tier-auto","messages":[{"role":"user","content":"Hello LLM Hub!"}]}'
```

### Anthropic-Compatible Clients (Claude Code, Anthropic SDK)

```bash
export ANTHROPIC_BASE_URL="http://127.0.0.1:8790"
export ANTHROPIC_AUTH_TOKEN="sk-claude"
export ANTHROPIC_MODEL="tier-t1"
```

Use any `sk-<appname>` API key (or `X-Client-App` header) for automatic per-client token & savings attribution.

---

## Privacy & Security / 隐私与安全

- **100% Local**: Zero cloud telemetry, zero external tracking.
- **Protected Local State**: All API keys are stored strictly on your machine (`~/Library/Application Support/LLMHub/state.json` on macOS, `0600` permissions) and are never returned in plaintext by management GET APIs.
- **Safe Backups**: Supports both redacted (shareable) and full JSON config export/import.

---

## License

Released under the [MIT License](LICENSE). See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) for bundled SIL OFL 1.1 pixel font attributions.
