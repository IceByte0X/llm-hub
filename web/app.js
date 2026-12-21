(() => {
  'use strict';

  const state = {
    overview: null,
    providers: [],
    templates: [],
    promos: [],
    hideExpiredPromos: false,
    radarCache: { models: [] },
    openrouterKeySet: false,
    settings: {},
    regionFilter: 'all',
    activeTab: 'overview',
    soundOn: true,
    motion: 'full',
    fontMode: 'pixel',
    combo: 1,
    qBlockHits: 0,
    brickCombo: 0,
    starRainbowTimer: null,
    lastFreeReqs: null,
    lastSavedCNY: 0,
    lastTotalSavedCNY: 0,
    mascotTipIdx: 0,
    mascotMinimized: false,
    achievements: {},
    bootEvaluated: false,
    probingIds: new Set(),
    rushHiScore: 0,
    rushTotalStomped: 0,
    templatePings: {},
    templatesPingedOnce: false,
    autoStartEnabled: false,
    discoveredModels: [],
    selectedDiscoveredModels: new Set(),
    expandedLogIds: new Set(),
    sseSource: null,
    sseReconnectTimer: null,
    sseRefreshTimer: null,
    watchingClipboardUntil: 0,
    lastCaughtClipboard: '',
    caughtClipboardText: '',
    magicParseTimer: null,
    lastMagicParse: null,
    localScanResult: null,
  };

  const $ = (id) => document.getElementById(id);

  // =========================================================================
  // 0. Custom 16x16 Pixel-Art SVG Icon Helper (Zero OS Emojis)
  // =========================================================================
  function pxIcon(name, size = 16) {
    const sym = String(name || 'coin').replace(/_/g, '-');
    return `<svg class="px-ico" width="${size}" height="${size}" aria-hidden="true"><use href="#px-${sym}"/></svg>`;
  }

  // =========================================================================
  // 1. Pure Web Audio API 8-bit Chiptune Sound Engine (Zero External Files)
  // =========================================================================
  const soundFX = (() => {
    let ctx = null;

    function getCtx() {
      if (!state.soundOn) return null;
      const AudioCtx = window.AudioContext || window.webkitAudioContext;
      if (!AudioCtx) return null;
      if (!ctx) {
        try { ctx = new AudioCtx(); } catch (_) { return null; }
      }
      if (ctx.state === 'suspended') {
        ctx.resume().catch(() => {});
      }
      return ctx;
    }

    function playTone(freq, startOffset, duration, type = 'square', peakGain = 0.075, slideTo = null) {
      const ac = getCtx();
      if (!ac) return;
      const now = ac.currentTime + startOffset;
      const osc = ac.createOscillator();
      const gain = ac.createGain();
      osc.type = type;
      osc.frequency.setValueAtTime(freq, now);
      if (slideTo) {
        osc.frequency.exponentialRampToValueAtTime(Math.max(30, slideTo), now + duration);
      }
      gain.gain.setValueAtTime(0.0001, now);
      gain.gain.linearRampToValueAtTime(peakGain, now + 0.012);
      gain.gain.exponentialRampToValueAtTime(0.0001, now + duration);
      osc.connect(gain);
      gain.connect(ac.destination);
      osc.start(now);
      osc.stop(now + duration + 0.02);
    }

    function unlock() {
      if (!state.soundOn) return;
      const ac = getCtx();
      if (ac && ac.state === 'suspended') {
        ac.resume().catch(() => {});
      }
    }

    return {
      unlock,
      // Classic Mario Coin Ding: B5 -> E6
      coin() {
        playTone(987.77, 0, 0.085, 'square', 0.065);
        playTone(1318.51, 0.075, 0.24, 'square', 0.07);
        playTone(1318.51, 0.075, 0.22, 'triangle', 0.045);
      },
      // Ascending cheerful 6-note powerup arpeggio
      powerup() {
        const notes = [523.25, 659.25, 783.99, 1046.5, 1318.51, 1567.98];
        notes.forEach((f, i) => {
          playTone(f, i * 0.055, 0.11, 'square', 0.055);
          playTone(f * 0.5, i * 0.055, 0.11, 'triangle', 0.035);
        });
      },
      // Classic downward-stepped warp-pipe swoosh
      pipe() {
        const steps = [440, 349.23, 277.18, 220];
        steps.forEach((f, i) => {
          playTone(f, i * 0.038, 0.065, 'square', 0.05, f * 0.88);
        });
      },
      // Soft low arcade thud for errors / deletes
      bump() {
        playTone(150, 0, 0.13, 'triangle', 0.095, 62);
        playTone(95, 0.03, 0.10, 'square', 0.04, 52);
      },
      // Crisp tiny button tap
      click() {
        playTone(680, 0, 0.032, 'triangle', 0.055, 860);
      },
      // Triumphant 3/3 stage clear fanfare
      stageClear() {
        const seq = [
          [523.25, 0.00, 0.10],
          [659.25, 0.09, 0.10],
          [783.99, 0.18, 0.10],
          [1046.5, 0.27, 0.16],
          [783.99, 0.44, 0.10],
          [1046.5, 0.54, 0.30],
        ];
        seq.forEach(([f, t, d]) => {
          playTone(f, t, d, 'square', 0.06);
          playTone(f * 0.5, t, d, 'triangle', 0.04);
        });
      },
      // Classic 1-UP chime on achievement unlock
      oneUp() {
        const seq = [1318.51, 1567.98, 2637.02, 2093.0, 2349.32, 3135.96];
        seq.forEach((f, i) => {
          playTone(f, i * 0.07, 0.12, 'square', 0.052);
        });
      },
      // Classic Mario upward jump sweep
      jump(isDouble = false) {
        if (isDouble) {
          playTone(390, 0, 0.12, 'square', 0.055, 880);
          playTone(520, 0.03, 0.09, 'triangle', 0.04, 1040);
        } else {
          playTone(250, 0, 0.14, 'square', 0.058, 640);
          playTone(190, 0, 0.12, 'triangle', 0.04, 480);
        }
      },
      // Punchy 429 Goomba stomp pop
      stomp() {
        playTone(340, 0, 0.075, 'square', 0.075, 110);
        playTone(540, 0.055, 0.11, 'square', 0.06, 860);
        playTone(260, 0.02, 0.08, 'triangle', 0.05, 95);
      },
      // Super Star upbeat invincibility jingle
      starPower() {
        const notes = [1046.5, 1046.5, 1046.5, 880, 1046.5, 1318.51, 1567.98, 2093.0];
        notes.forEach((f, i) => {
          playTone(f, i * 0.058, 0.085, 'square', 0.052);
          playTone(f * 0.5, i * 0.058, 0.085, 'triangle', 0.032);
        });
      },
      // Classic descending 4-note arcade game over melody
      gameOver() {
        const seq = [
          [493.88, 0.00, 0.15, 466.16],
          [466.16, 0.16, 0.15, 440.0],
          [440.0, 0.32, 0.16, 392.0],
          [349.23, 0.49, 0.36, 261.63],
        ];
        seq.forEach(([f, t, d, sl]) => {
          playTone(f, t, d, 'square', 0.062, sl);
          playTone(f * 0.5, t, d, 'triangle', 0.042, sl * 0.5);
        });
      },
    };
  })();

  // =========================================================================
  // 2. Lightweight Particle FX Canvas (Coin Showers & Stage Clear Bursts)
  // =========================================================================
  const fxEngine = (() => {
    let canvas = null;
    let ctx = null;
    let particles = [];
    let rafId = null;

    function ensureCanvas() {
      if (!canvas) {
        canvas = $('fxCanvas');
        if (!canvas) return false;
        ctx = canvas.getContext('2d');
        resize();
        window.addEventListener('resize', resize);
      }
      return !!ctx;
    }

    function resize() {
      if (!canvas) return;
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      canvas.width = Math.floor(window.innerWidth * dpr);
      canvas.height = Math.floor(window.innerHeight * dpr);
      if (ctx) ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    }

    function spawnBurst(x, y, count = 22, kind = 'coins') {
      if (!ensureCanvas()) return;
      const effectiveCount = state.motion === 'reduced' ? Math.min(8, count) : count;
      const palette = kind === 'clear'
        ? ['#facc15', '#22c55e', '#fbbf24', '#38bdf8', '#f87171']
        : kind === 'fire'
          ? ['#ef4444', '#f97316', '#facc15', '#fef08a']
          : ['#facc15', '#fbbf24', '#f59e0b', '#fef08a'];
      for (let i = 0; i < effectiveCount; i++) {
        const angle = -Math.PI * 0.9 + Math.random() * Math.PI * 0.8;
        const speed = 3.2 + Math.random() * 5.8;
        particles.push({
          x,
          y,
          vx: Math.cos(angle) * speed + (Math.random() - 0.5) * 2.4,
          vy: Math.sin(angle) * speed - 2.2,
          size: 5 + Math.random() * 5,
          color: palette[i % palette.length],
          shape: i % 3 === 0 ? 'star' : 'coin',
          spin: Math.random() * Math.PI * 2,
          vSpin: (Math.random() - 0.5) * 0.3,
          life: 1,
          decay: 0.014 + Math.random() * 0.012,
        });
      }
      startLoop();
    }

    function coinShower() {
      if (!ensureCanvas()) return;
      const w = window.innerWidth;
      const total = state.motion === 'reduced' ? 24 : 72;
      const colors = ['#facc15', '#fbbf24', '#f59e0b', '#22c55e', '#fde047', '#38bdf8'];
      for (let i = 0; i < total; i++) {
        particles.push({
          x: Math.random() * w,
          y: -14 - Math.random() * 140,
          vx: (Math.random() - 0.5) * 2.8,
          vy: 2.6 + Math.random() * 4.5,
          size: 6 + Math.random() * 5,
          color: colors[i % colors.length],
          shape: i % 4 === 0 ? 'star' : 'coin',
          spin: Math.random() * Math.PI * 2,
          vSpin: 0.14 + Math.random() * 0.18,
          life: 1,
          decay: 0.007 + Math.random() * 0.006,
        });
      }
      startLoop();
    }

    function drawStar(c, x, y, r) {
      c.beginPath();
      for (let i = 0; i < 5; i++) {
        const a = (i * 4 * Math.PI) / 5 - Math.PI / 2;
        const px = x + Math.cos(a) * r;
        const py = y + Math.sin(a) * r;
        if (i === 0) c.moveTo(px, py);
        else c.lineTo(px, py);
      }
      c.closePath();
      c.fill();
    }

    function tick() {
      if (!ctx || !canvas) return;
      ctx.clearRect(0, 0, window.innerWidth, window.innerHeight);
      for (let i = particles.length - 1; i >= 0; i--) {
        const p = particles[i];
        p.x += p.vx;
        p.y += p.vy;
        p.vy += 0.22;
        p.spin += p.vSpin;
        p.life -= p.decay;
        if (p.life <= 0 || p.y > window.innerHeight + 30) {
          particles.splice(i, 1);
          continue;
        }
        ctx.save();
        ctx.globalAlpha = Math.max(0, Math.min(1, p.life));
        ctx.translate(p.x, p.y);
        if (p.shape === 'star') {
          ctx.rotate(p.spin);
          ctx.fillStyle = p.color;
          drawStar(ctx, 0, 0, p.size);
        } else {
          const sx = Math.max(0.25, Math.abs(Math.cos(p.spin)));
          ctx.scale(sx, 1);
          ctx.beginPath();
          ctx.arc(0, 0, p.size, 0, Math.PI * 2);
          ctx.fillStyle = p.color;
          ctx.fill();
          ctx.lineWidth = 1.6;
          ctx.strokeStyle = '#92400e';
          ctx.stroke();
        }
        ctx.restore();
      }
      if (particles.length > 0) {
        rafId = requestAnimationFrame(tick);
      } else {
        rafId = null;
      }
    }

    function startLoop() {
      if (!rafId) rafId = requestAnimationFrame(tick);
    }

    return { spawnBurst, coinShower };
  })();

  // =========================================================================
  // 3. Theme, Font, Sound & Motion Controls
  // =========================================================================
  function syncThemeStickers() {
    // Theme star icons switch via CSS (.star-day / .star-night) on inline pixel SVGs.
  }

  function initPreferences() {
    // Theme: Default to Daylight Mario Kingdom ('light') unless user chose dark
    const savedTheme = localStorage.getItem('llmhub_theme');
    const theme = savedTheme === 'dark' ? 'dark' : 'light';
    document.documentElement.setAttribute('data-theme', theme);
    $('themeIcon').innerHTML = pxIcon(theme === 'dark' ? 'moon' : 'sun', 16);
    syncThemeStickers(theme);

    // Display font toggle: Default to 'pixel' (FusionPixel), can toggle to 'clean' (PingFang)
    state.fontMode = localStorage.getItem('llmhub_font') === 'clean' ? 'clean' : 'pixel';
    document.documentElement.setAttribute('data-font', state.fontMode);
    updateFontUI();

    // Sound: default ON
    state.soundOn = localStorage.getItem('llmhub_sound') !== 'off';
    updateSoundUI();

    // Motion: default FULL
    state.motion = localStorage.getItem('llmhub_motion') === 'reduced' ? 'reduced' : 'full';
    document.documentElement.setAttribute('data-motion', state.motion);
    updateMotionUI();

    // Mascot minimized preference
    state.mascotMinimized = localStorage.getItem('llmhub_mascot_min') === '1';
    $('mascotBuddy').classList.toggle('minimized', state.mascotMinimized);

    // Coin Rush local records
    state.rushHiScore = Number(localStorage.getItem('llmhub_rush_hiscore') || 0) || 0;
    state.rushTotalStomped = Number(localStorage.getItem('llmhub_rush_stomped_total') || 0) || 0;

    // Achievements
    try {
      state.achievements = JSON.parse(localStorage.getItem('llmhub_achievements_v1') || '{}') || {};
    } catch (_) {
      state.achievements = {};
    }
    updateAchievementBadgeCount();
  }

  function toggleTheme() {
    const cur = document.documentElement.getAttribute('data-theme');
    const next = cur === 'dark' ? 'light' : 'dark';
    document.documentElement.setAttribute('data-theme', next);
    localStorage.setItem('llmhub_theme', next);
    $('themeIcon').innerHTML = pxIcon(next === 'dark' ? 'moon' : 'sun', 16);
    syncThemeStickers(next);
    if (coinRush.isOpen()) coinRush.renderIdleFrame();
    soundFX.pipe();
    toast(
      next === 'dark' ? '已切换至「地下城堡暗夜模式」' : '已切换至「晴空王国模式」',
      'gold',
      next === 'dark' ? 'moon' : 'sun'
    );
  }

  function updateFontUI() {
    const isPixel = state.fontMode === 'pixel';
    const lbl = $('fontToggleLabel');
    if (lbl) lbl.textContent = isPixel ? '像素字' : '清晰体';
    const btn = $('btnFontToggle');
    if (btn) {
      btn.classList.toggle('is-off', !isPixel);
      btn.title = isPixel ? '当前：中文像素标题体（点击切换为清晰 PingFang 体）' : '当前：清晰体（点击切回中文像素街机标题体）';
    }
  }

  function toggleFontMode() {
    state.fontMode = state.fontMode === 'pixel' ? 'clean' : 'pixel';
    localStorage.setItem('llmhub_font', state.fontMode);
    document.documentElement.setAttribute('data-font', state.fontMode);
    updateFontUI();
    soundFX.click();
    toast(
      state.fontMode === 'pixel' ? '已切换为「像素街机标题字体 (Fusion Pixel)」' : '已切换为「清晰无衬线字体 (PingFang SC)」',
      'gold',
      'font_px'
    );
  }

  function updateSoundUI() {
    $('soundIcon').innerHTML = pxIcon(state.soundOn ? 'sound_on' : 'sound_off', 16);
    $('btnSound').classList.toggle('is-off', !state.soundOn);
    $('btnSound').title = state.soundOn ? '8-bit 音效：已开启（点击静音）' : '8-bit 音效：已静音（点击开启）';
  }

  function toggleSound() {
    state.soundOn = !state.soundOn;
    localStorage.setItem('llmhub_sound', state.soundOn ? 'on' : 'off');
    updateSoundUI();
    if (state.soundOn) {
      soundFX.coin();
      toast('8-bit 街机音效已开启！', 'gold', 'sound_on');
    } else {
      toast('已静音，保持安静巡航', 'gold', 'sound_off');
    }
  }

  function updateMotionUI() {
    const reduced = state.motion === 'reduced';
    $('motionIcon').innerHTML = pxIcon(reduced ? 'bolt' : 'sparkle', 16);
    $('btnMotion').classList.toggle('is-off', reduced);
    $('btnMotion').title = reduced ? '动效强度：轻量省电（点击切回满血动效）' : '动效强度：满血街机（点击切换轻量）';
  }

  function toggleMotion() {
    state.motion = state.motion === 'reduced' ? 'full' : 'reduced';
    localStorage.setItem('llmhub_motion', state.motion);
    document.documentElement.setAttribute('data-motion', state.motion);
    updateMotionUI();
    soundFX.click();
    toast(
      state.motion === 'reduced' ? '已切换为轻量动效模式' : '已恢复满血街机动效！',
      'gold',
      state.motion === 'reduced' ? 'bolt' : 'sparkle'
    );
  }

  // =========================================================================
  // 4. Floating Coin Popup & Animated Number Rollers
  // =========================================================================
  function spawnFloatingPop(hostId, text = '+1', iconName = 'coin') {
    const host = $(hostId);
    if (!host) return;
    const el = document.createElement('span');
    el.className = 'coin-pop-float';
    el.innerHTML = `${iconName ? pxIcon(iconName, 16) : ''}<span>${esc(text)}</span>`;
    host.appendChild(el);
    setTimeout(() => el.remove(), 820);
  }

  function animateValue(el, from, to, prefix = '', decimals = 2) {
    if (!el) return;
    if (state.motion === 'reduced' || Math.abs(to - from) < 0.001) {
      el.textContent = `${prefix}${Number(to).toFixed(decimals)}`;
      return;
    }
    const start = performance.now();
    const dur = 480;
    function step(ts) {
      const p = Math.min(1, (ts - start) / dur);
      const eased = 1 - Math.pow(1 - p, 3);
      const val = from + (to - from) * eased;
      el.textContent = `${prefix}${val.toFixed(decimals)}`;
      if (p < 1) requestAnimationFrame(step);
    }
    requestAnimationFrame(step);
  }

  function bumpCombo(delta = 1) {
    state.combo = Math.max(1, state.combo + delta);
    $('hudComboCount').textContent = `x${state.combo}`;
    const pill = $('hudComboPill');
    pill.classList.add('combo-hot');
    setTimeout(() => pill.classList.remove('combo-hot'), 650);
  }

  // =========================================================================
  // 5. Real Achievement Badge System (10 Achievements)
  // =========================================================================
  const ACHIEVEMENT_DEFS = [
    { id: 'first_gold', icon: 'coin', title: '第一桶金', desc: '首次成功转发免费请求，正式开启省钱之旅' },
    { id: 'global_radar', icon: 'globe', title: '全球雷达手', desc: '刷新一次 OpenRouter 免费额度雷达' },
    { id: 'three_tiers', icon: 'star', title: '三档齐开', desc: 'T1 / T2 / T3 三档均配置有可用健康节点' },
    { id: 'tool_master', icon: 'wrench', title: '工具大师', desc: '至少 1 个模型通过 3 步体检并拿到 ToolCall 通关' },
    { id: 'dual_clients', icon: 'mushroom', title: '多端合体', desc: '同时接入 2 个及以上客户端（如 Claude Code + Cursor）并产生记录' },
    { id: 'zero_gate', icon: 'gate', title: '零元铁闸', desc: '开启「严格零成本模式」锁死预算红线' },
    { id: 'savings_tycoon', icon: 'crown', title: '省钱大亨', desc: '累计估算节省金额达到 ¥1.00 以上' },
    { id: 'qblock_combo', icon: 'qblock', title: '问号砖块连击王', desc: '连续顶 HUD 金色 ? 问号砖块达到 5 连击' },
    { id: 'stomp_429', icon: 'goomba', title: '踩扁 429 达人', desc: '在「摸鱼冲刺」中累计踩扁 5 只 429 限流板栗仔' },
    { id: 'coin_rush_1500', icon: 'gamepad', title: '摸鱼冲刺 1500 分', desc: '在「摸鱼冲刺」单局得分突破 1500 分' },
  ];

  function saveAchievements() {
    try {
      localStorage.setItem('llmhub_achievements_v1', JSON.stringify(state.achievements));
    } catch (_) {}
  }

  function updateAchievementBadgeCount() {
    const unlocked = ACHIEVEMENT_DEFS.filter((a) => !!state.achievements[a.id]).length;
    const badge = $('achCountBadge');
    if (badge) badge.textContent = `${unlocked}/${ACHIEVEMENT_DEFS.length}`;
  }

  function unlockAchievement(id, silent = false) {
    if (state.achievements[id]) return false;
    const def = ACHIEVEMENT_DEFS.find((a) => a.id === id);
    if (!def) return false;
    state.achievements[id] = { unlockedAt: new Date().toISOString() };
    saveAchievements();
    updateAchievementBadgeCount();
    if (!silent) {
      soundFX.oneUp();
      showAchievementToast(def);
      fxEngine.spawnBurst(window.innerWidth - 140, 80, 26, 'clear');
    }
    if (!$('achievementModal').classList.contains('hidden')) {
      renderAchievementModal();
    }
    return true;
  }

  function showAchievementToast(def) {
    const stack = $('achToastStack');
    if (!stack) return;
    const starSym = document.documentElement.getAttribute('data-theme') === 'dark'
      ? 'star-neon'
      : 'star';
    const el = document.createElement('div');
    el.className = 'ach-unlock-toast';
    el.innerHTML = `
      <div class="ach-unlock-star">${pxIcon(starSym, 34)}</div>
      <div>
        <div class="ach-unlock-eyebrow">1-UP · STAGE CLEAR!</div>
        <div class="ach-unlock-name">${pxIcon(def.icon, 16)}<span>${esc(def.title)}</span></div>
        <div class="ach-unlock-sub">${esc(def.desc)}</div>
      </div>
    `;
    stack.appendChild(el);
    setTimeout(() => {
      el.style.opacity = '0';
      el.style.transform = 'translateX(30px)';
      el.style.transition = 'all 0.28s ease';
      setTimeout(() => el.remove(), 300);
    }, 4200);
  }

  function evaluateAchievements(silent = false) {
    const ov = state.overview;
    if (ov) {
      const logs = ov.recent_logs || [];
      const byClient = ov.today?.by_client || {};

      // 1. First Gold: any free request succeeded
      const hasFreeSuccess = (ov.today?.free_requests || 0) > 0
        || logs.some((l) => l.status >= 200 && l.status < 300 && (l.saved_usd > 0 || !l.is_paid));
      if (hasFreeSuccess) unlockAchievement('first_gold', silent);

      // 2. Global Radar: radar cache populated
      if ((state.radarCache?.models || []).length > 0 && state.radarCache?.updated_at) {
        unlockAchievement('global_radar', silent);
      }

      // 3. Three Tiers: T1, T2, T3 all have >= 1 healthy provider
      const tiers = ov.tiers || [];
      if (tiers.length === 3 && tiers.every((t) => (t.healthy || 0) > 0)) {
        unlockAchievement('three_tiers', silent);
      }

      // 4. Tool Master: at least one provider passed probe connectivity + tool_calling
      const hasToolPass = state.providers.some(
        (p) => p.last_probe?.connectivity?.passed && p.last_probe?.tool_calling?.passed
      );
      if (hasToolPass) unlockAchievement('tool_master', silent);

      // 5. Multi-Client: >= 2 distinct active clients
      const activeClients = new Set();
      Object.entries(byClient).forEach(([k, v]) => {
        if ((v?.requests || 0) > 0) activeClients.add(k);
      });
      logs.forEach((l) => { if (l.client) activeClients.add(l.client); });
      if (activeClients.size >= 2) unlockAchievement('dual_clients', silent);

      // 6. Zero Gate: strict zero cost enabled
      if (ov.strict_zero_cost) unlockAchievement('zero_gate', silent);

      // 7. Savings Tycoon: cumulative saved >= ¥1.00
      if ((ov.cumulative?.saved_cny || 0) >= 1.0) unlockAchievement('savings_tycoon', silent);
    }

    // 9 & 10. Coin Rush achievements
    if (state.rushTotalStomped >= 5) unlockAchievement('stomp_429', silent);
    if (state.rushHiScore >= 1500) unlockAchievement('coin_rush_1500', silent);
  }

  function renderAchievementModal() {
    const unlockedCount = ACHIEVEMENT_DEFS.filter((a) => !!state.achievements[a.id]).length;
    const pct = Math.round((unlockedCount / ACHIEVEMENT_DEFS.length) * 100);
    $('achSummaryText').textContent = `已解锁 ${unlockedCount} / ${ACHIEVEMENT_DEFS.length} 枚徽章 (${pct}%) · 实时追踪网关省钱与街机挑战`;
    $('achProgressFill').style.width = `${pct}%`;

    $('achGrid').innerHTML = ACHIEVEMENT_DEFS.map((a) => {
      const rec = state.achievements[a.id];
      const unlocked = !!rec;
      const statusHtml = rec?.unlockedAt
        ? `${pxIcon('check', 12)} <span>已于 ${new Date(rec.unlockedAt).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })} 解锁</span>`
        : `${pxIcon('lock', 12)} <span>待达成</span>`;
      return `
        <div class="ach-card ${unlocked ? 'unlocked' : 'locked'}">
          <div class="ach-icon">${pxIcon(a.icon, 26)}</div>
          <div>
            <div class="ach-title">${esc(a.title)} ${unlocked ? '<span class="badge badge-gold">CLEAR</span>' : ''}</div>
            <div class="ach-desc">${esc(a.desc)}</div>
            <div class="ach-status inline-ico-text">${statusHtml}</div>
          </div>
        </div>
      `;
    }).join('');
  }

  // =========================================================================
  // 6. Interactive Mario Golden ? Question Block (Top HUD)
  // =========================================================================
  function getQuestionBlockTip() {
    const ov = state.overview;
    const saved = Number(ov?.cumulative?.saved_cny || 0).toFixed(2);
    const healthyTotal = (ov?.tiers || []).reduce((acc, t) => acc + (t.healthy || 0), 0);
    const radarCount = (state.radarCache?.models || []).length;
    const tips = [
      { icon: 'coin', msg: `累计已帮你省下 ¥${saved}！继续快乐白嫖！` },
      { icon: 'pipe', msg: `当前共有 ${healthyTotal} 个健康模型节点在线待命！` },
      radarCount > 0
        ? { icon: 'radar', msg: `免费雷达已缓存 ${radarCount} 个 OpenRouter :free 模型，随时可收编！` }
        : { icon: 'radar', msg: '点一下「刷新免费雷达」，一键搜刮全球最新 :free 模型！' },
      ov?.strict_zero_cost
        ? { icon: 'gate', msg: 'WORLD 0-¥ 严格零成本已锁死，绝对不误扣一分钱！' }
        : { icon: 'sparkle', msg: '点击右上角 WORLD 胶囊可一键切换「严格零成本模式」！' },
      { icon: 'gamepad', msg: '等任务无聊？点右上角「摸鱼冲刺」踩扁 429 板栗仔！' },
    ];
    return tips[Math.floor(Math.random() * tips.length)];
  }

  function hitQuestionBlock() {
    const btn = $('btnQuestionBlock');
    btn.classList.remove('bump');
    void btn.offsetWidth;
    btn.classList.add('bump');

    state.qBlockHits += 1;
    bumpCombo(1);
    spawnFloatingPop('qBlockPopHost', state.qBlockHits >= 5 ? 'COMBO x5!' : '+1', state.qBlockHits >= 5 ? 'star' : 'coin');

    const pips = $('qBlockPips').querySelectorAll('.pip');
    pips.forEach((pip, idx) => pip.classList.toggle('lit', idx < state.qBlockHits));

    if (state.qBlockHits >= 5) {
      soundFX.powerup();
      fxEngine.coinShower();
      unlockAchievement('qblock_combo', false);
      toast('COMBO x5 金币雨触发！超级省钱 Buff 已拉满！', 'ok', 'star');
      setTimeout(() => {
        state.qBlockHits = 0;
        pips.forEach((pip) => pip.classList.remove('lit'));
      }, 1100);
    } else {
      soundFX.coin();
      const rect = btn.getBoundingClientRect();
      fxEngine.spawnBurst(rect.left + rect.width / 2, rect.top, 8, 'coins');
      const tip = getQuestionBlockTip();
      toast(tip.msg, 'gold', tip.icon);
    }
  }

  // =========================================================================
  // 6B. TOY A: On-Dashboard Interactive 3-Brick Mario Smash Strip
  // =========================================================================
  function triggerStarRainbowBorder() {
    clearTimeout(state.starRainbowTimer);
    document.body.classList.add('star-rainbow-active');
    const buffBadge = $('brickBuffBadge');
    if (buffBadge) buffBadge.classList.remove('hidden');
    state.starRainbowTimer = setTimeout(() => {
      document.body.classList.remove('star-rainbow-active');
      if (buffBadge) buffBadge.classList.add('hidden');
    }, 3000);
  }

  function hitSmashBrick(idx, btn) {
    btn.classList.remove('bump');
    void btn.offsetWidth;
    btn.classList.add('bump');

    state.brickCombo += 1;
    bumpCombo(1);

    const badge = $('brickComboBadge');
    if (badge) badge.textContent = `SMASH x${state.brickCombo}`;

    const hostId = `brickPop${idx}`;
    const rect = btn.getBoundingClientRect();
    const cx = rect.left + rect.width / 2;
    const cy = rect.top + 4;
    const isQBlock = idx === 1;
    const roll = Math.random();
    const hintEl = $('brickStripHint');

    // Center ? block has higher power-up rate; side bricks pop coins or surprise items
    const powerupThreshold = isQBlock ? 0.52 : 0.72;
    if (roll < powerupThreshold) {
      // Crisp Mario Coin!
      soundFX.coin();
      const coinBonus = state.brickCombo % 10 === 0 ? '+10' : '+1';
      spawnFloatingPop(hostId, coinBonus, 'coin');
      fxEngine.spawnBurst(cx, cy, state.brickCombo % 10 === 0 ? 18 : 8, 'coins');
      if (hintEl) {
        hintEl.textContent = state.brickCombo % 10 === 0
          ? `十连顶砖奖励！一口气爆出 10 枚幸运省钱金币（累计 ${state.brickCombo} 击）`
          : `叮！顶出黄金币，连击 SMASH x${state.brickCombo}（猛戳中间 ? 砖更容易出道具！）`;
      }
    } else {
      const sub = Math.random();
      if (sub < 0.28) {
        // Super Star -> 3s Rainbow Border Shimmer!
        soundFX.starPower();
        spawnFloatingPop(hostId, 'STAR!', 'star');
        fxEngine.spawnBurst(cx, cy, 24, 'clear');
        triggerStarRainbowBorder();
        if (hintEl) hintEl.textContent = '爆出无敌星！控制台进入 3 秒彩虹无敌护体状态！';
      } else if (sub < 0.54) {
        // Red Super Mushroom
        soundFX.powerup();
        spawnFloatingPop(hostId, 'POWER!', 'mushroom');
        fxEngine.spawnBurst(cx, cy, 14, 'coins');
        if (hintEl) hintEl.textContent = '爆出超级蘑菇！T2 工具调用火力瞬间翻倍！';
      } else if (sub < 0.78) {
        // 1-UP Green Mushroom
        soundFX.oneUp();
        spawnFloatingPop(hostId, '+1UP', 'oneup');
        fxEngine.spawnBurst(cx, cy, 18, 'clear');
        if (hintEl) hintEl.textContent = '爆出 1-UP 绿蘑菇！免费白嫖续航 +1 命！';
      } else {
        // Fire Flower
        soundFX.powerup();
        spawnFloatingPop(hostId, 'FIRE!', 'fireflower');
        fxEngine.spawnBurst(cx, cy, 18, 'fire');
        if (hintEl) hintEl.textContent = '爆出火焰花！一键灼烧 429 限流与风控拦截！';
      }
    }
  }

  // =========================================================================
  // 6C. TOY B: Coin Rush Mini-Stage (0% CPU when closed!)
  // =========================================================================
  const coinRush = (() => {
    const W = 760;
    const H = 300;
    const GROUND_Y = 248;
    const GRAVITY = 0.62;
    const JUMP_VY = -11.3;
    const DOUBLE_JUMP_VY = -10.0;

    let open = false;
    let running = false;
    let gameOver = false;
    let rafId = null;
    let lastTs = 0;

    let canvas = null;
    let ctx = null;

    // World & Gameplay State
    let worldScroll = 0;
    let speed = 4.6;
    let score = 0;
    let runCoins = 0;
    let runStomped = 0;
    let stompCombo = 1;
    let starTimer = 0; // seconds remaining of Super Star
    let frameTick = 0;

    let hero = null;
    let blocks = [];
    let coins = [];
    let stars = [];
    let enemies = [];
    let popups = [];
    let sparks = [];
    let spawnCooldown = 0;
    let blockCooldown = 0;
    let coinCooldown = 0;
    let qBlockCounter = 0;

    function getBonusMultiplier() {
      const freeReqs = Number(state.overview?.today?.free_requests || 0);
      return Number((1 + Math.min(2.0, Math.floor(freeReqs / 5) * 0.1)).toFixed(1));
    }

    function syncTieInBadges() {
      const todayCNY = Number(state.overview?.today?.saved_cny || 0);
      const mult = getBonusMultiplier();
      if ($('rushRealSavedBadge')) $('rushRealSavedBadge').textContent = `真实已省 ¥${todayCNY.toFixed(2)}`;
      if ($('rushRealBonusBadge')) $('rushRealBonusBadge').textContent = `免费池加成 x${mult.toFixed(1)}`;
      if ($('rushTotalStompBadge')) $('rushTotalStompBadge').textContent = `累计踩扁 429: ${state.rushTotalStomped}`;
      if ($('rushHiScore')) $('rushHiScore').textContent = String(state.rushHiScore).padStart(5, '0');
    }

    function updateHUD() {
      if ($('rushScore')) $('rushScore').textContent = String(Math.floor(score)).padStart(5, '0');
      if ($('rushHiScore')) $('rushHiScore').textContent = String(state.rushHiScore).padStart(5, '0');
      if ($('rushCoins')) $('rushCoins').textContent = String(runCoins);
      if ($('rushStomped')) $('rushStomped').textContent = String(runStomped);
      const buffEl = $('rushBuffText');
      if (buffEl) {
        if (starTimer > 0) {
          buffEl.textContent = `STAR ${starTimer.toFixed(1)}s`;
          buffEl.classList.add('star-active');
        } else {
          buffEl.textContent = `COMBO x${stompCombo}`;
          buffEl.classList.remove('star-active');
        }
      }
    }

    function resetRunState() {
      worldScroll = 0;
      speed = 4.6;
      score = 0;
      runCoins = 0;
      runStomped = 0;
      stompCombo = 1;
      starTimer = 0;
      frameTick = 0;
      hero = {
        x: 108,
        y: GROUND_Y - 30,
        w: 28,
        h: 30,
        vy: 0,
        grounded: true,
        jumpsLeft: 2,
        runPhase: 0,
      };
      blocks = [];
      coins = [];
      stars = [];
      enemies = [];
      popups = [];
      sparks = [];
      spawnCooldown = 48;
      blockCooldown = 68;
      coinCooldown = 26;
      qBlockCounter = 0;
      updateHUD();
    }

    function ensureCanvas() {
      if (!canvas) {
        canvas = $('coinRushCanvas');
        if (!canvas) return false;
        ctx = canvas.getContext('2d');
      }
      if (ctx) ctx.imageSmoothingEnabled = false;
      return !!ctx;
    }

    function stopLoop() {
      if (rafId !== null) {
        cancelAnimationFrame(rafId);
        rafId = null;
      }
      running = false;
    }

    function openModal() {
      if (!ensureCanvas()) return;
      open = true;
      gameOver = false;
      resetRunState();
      syncTieInBadges();
      $('coinRushModal').classList.remove('hidden');

      // Show crisp start overlay (0% CPU until player hits Start!)
      $('coinRushOverlay').classList.remove('hidden');
      $('rushOvEyebrow').textContent = 'WORLD 0-¥ · COIN RUSH';
      $('rushOvTitle').textContent = '金币侠冲刺 · 踩扁 429!';
      $('rushOvDesc').textContent = '顶起上方 ? 砖爆金币与 5 秒无敌星，踩头消灭 429 板栗仔，跳过 20001 风控火球！';
      $('rushOvStats').classList.add('hidden');
      $('rushStartLabel').textContent = '开始冲刺';

      renderFrame();
      soundFX.pipe();
    }

    function closeModal() {
      stopLoop();
      open = false;
      $('coinRushModal').classList.add('hidden');
    }

    function startRun() {
      if (!ensureCanvas()) return;
      stopLoop();
      resetRunState();
      syncTieInBadges();
      gameOver = false;
      running = true;
      $('coinRushOverlay').classList.add('hidden');
      soundFX.coin();
      lastTs = performance.now();
      rafId = requestAnimationFrame(loop);
    }

    function doJump() {
      if (!open) return;
      if (!running) {
        startRun();
        return;
      }
      if (!hero) return;
      if (hero.grounded) {
        hero.vy = JUMP_VY;
        hero.grounded = false;
        hero.jumpsLeft = 1;
        soundFX.jump(false);
        addSparks(hero.x + hero.w / 2, hero.y + hero.h, '#fef08a', 6);
      } else if (hero.jumpsLeft > 0) {
        hero.vy = DOUBLE_JUMP_VY;
        hero.jumpsLeft -= 1;
        soundFX.jump(true);
        addSparks(hero.x + hero.w / 2, hero.y + hero.h, '#38bdf8', 9);
      }
    }

    function cutJump() {
      if (running && hero && hero.vy < -4.6) {
        hero.vy *= 0.58;
      }
    }

    function addPopup(x, y, text, color = '#fde047') {
      popups.push({ x, y, text, color, life: 42 });
    }

    function addSparks(x, y, color, count = 8) {
      for (let i = 0; i < count; i++) {
        sparks.push({
          x,
          y,
          vx: (Math.random() - 0.5) * 5.2,
          vy: -1.5 - Math.random() * 4.2,
          size: 3 + Math.floor(Math.random() * 3),
          color,
          life: 24 + Math.floor(Math.random() * 14),
        });
      }
    }

    function addScore(basePoints) {
      const mult = getBonusMultiplier();
      const gained = Math.round(basePoints * mult);
      score += gained;
      if (Math.floor(score) > state.rushHiScore) {
        state.rushHiScore = Math.floor(score);
        try { localStorage.setItem('llmhub_rush_hiscore', String(state.rushHiScore)); } catch (_) {}
      }
      if (score >= 1500) {
        unlockAchievement('coin_rush_1500', false);
      }
      return gained;
    }

    function recordStomp429() {
      runStomped += 1;
      state.rushTotalStomped += 1;
      try { localStorage.setItem('llmhub_rush_stomped_total', String(state.rushTotalStomped)); } catch (_) {}
      if ($('rushTotalStompBadge')) {
        $('rushTotalStompBadge').textContent = `累计踩扁 429: ${state.rushTotalStomped}`;
      }
      if (state.rushTotalStomped >= 5) {
        unlockAchievement('stomp_429', false);
      }
    }

    function triggerGameOver(reason) {
      stopLoop();
      gameOver = true;
      soundFX.gameOver();
      updateHUD();
      syncTieInBadges();

      $('coinRushOverlay').classList.remove('hidden');
      $('rushOvEyebrow').textContent = 'GAME OVER · 稍后再战';
      $('rushOvTitle').textContent = reason === '20001' ? '撞上 20001 风控火球啦！' : '被 429 限流板栗仔撞倒了！';
      $('rushOvDesc').textContent = '小提示：踩在 429 头顶可弹跳连击，顶 ? 砖拿到无敌星可以直接撞飞一切！';
      const statsEl = $('rushOvStats');
      statsEl.classList.remove('hidden');
      statsEl.innerHTML = `
        <span class="badge badge-gold tabular-nums">本局得分 ${Math.floor(score)}</span>
        <span class="badge badge-green tabular-nums">踩扁 429: ${runStomped}</span>
        <span class="badge badge-blue tabular-nums">收集金币: ${runCoins}</span>
      `;
      $('rushStartLabel').textContent = '再来一局';
    }

    function spawnEntities(dtScale) {
      // Spawn floating ? Question Blocks overhead
      blockCooldown -= dtScale;
      if (blockCooldown <= 0) {
        qBlockCounter += 1;
        const bx = W + 40;
        const by = 144 + Math.floor(Math.random() * 24);
        const hasStar = qBlockCounter % 3 === 0 || Math.random() < 0.34;
        blocks.push({
          x: bx,
          y: by,
          w: 32,
          h: 32,
          used: false,
          bump: 0,
          hasStar,
        });
        // Occasionally add a flanking terracotta brick
        if (Math.random() < 0.45) {
          blocks.push({
            x: bx + 34,
            y: by,
            w: 32,
            h: 32,
            used: false,
            bump: 0,
            isBrick: true,
            hasStar: false,
          });
        }
        blockCooldown = 135 + Math.random() * 85;
      }

      // Spawn arcs of collectible golden coins
      coinCooldown -= dtScale;
      if (coinCooldown <= 0) {
        const arcCount = 3 + Math.floor(Math.random() * 3);
        const baseY = 178 + Math.floor(Math.random() * 30);
        for (let i = 0; i < arcCount; i++) {
          const arcOffset = Math.sin((i / Math.max(1, arcCount - 1)) * Math.PI) * 34;
          coins.push({
            x: W + 30 + i * 28,
            y: baseY - arcOffset,
            r: 9,
            spin: i * 0.6,
          });
        }
        coinCooldown = 80 + Math.random() * 65;
      }

      // Spawn enemies: 429 Goomba (stompable) & 20001 Fireball (jump over!)
      spawnCooldown -= dtScale;
      if (spawnCooldown <= 0) {
        const isFireball = score > 160 && Math.random() < 0.36;
        if (isFireball) {
          const baseY = GROUND_Y - 34 - Math.floor(Math.random() * 34);
          enemies.push({
            kind: '20001',
            x: W + 36,
            y: baseY,
            baseY,
            w: 28,
            h: 26,
            vx: 1.55 + Math.random() * 0.8,
            phase: Math.random() * Math.PI * 2,
            squashed: 0,
            dodged: false,
          });
        } else {
          enemies.push({
            kind: '429',
            x: W + 36,
            y: GROUND_Y - 30,
            w: 30,
            h: 30,
            vx: 0.75 + Math.random() * 0.65,
            phase: Math.random() * Math.PI * 2,
            squashed: 0,
            dodged: false,
          });
        }
        const difficultyTrim = Math.min(36, score / 75);
        spawnCooldown = Math.max(46, 94 - difficultyTrim + Math.random() * 44);
      }
    }

    function update(dt) {
      const dtScale = Math.min(2.0, dt / 16.6667);
      frameTick += dtScale;

      // Progressive arcade speed + Super Star rush boost
      const baseSpeed = Math.min(7.8, 4.6 + score / 1100);
      if (starTimer > 0) {
        starTimer = Math.max(0, starTimer - dt / 1000);
      }
      speed = starTimer > 0 ? baseSpeed * 1.32 : baseSpeed;
      worldScroll += speed * dtScale;
      score += 0.22 * dtScale * (starTimer > 0 ? 1.5 : 1);

      spawnEntities(dtScale);

      // Hero vertical physics
      const prevBottom = hero.y + hero.h;
      const prevTop = hero.y;
      hero.vy += GRAVITY * dtScale;
      hero.y += hero.vy * dtScale;
      hero.grounded = false;

      if (hero.y + hero.h >= GROUND_Y) {
        hero.y = GROUND_Y - hero.h;
        hero.vy = 0;
        hero.grounded = true;
        hero.jumpsLeft = 2;
      }
      if (hero.grounded) {
        hero.runPhase += speed * 0.085 * dtScale;
      }

      if (starTimer > 0 && Math.random() < 0.45) {
        const starColors = ['#facc15', '#38bdf8', '#f43f5e', '#4ade80', '#c084fc'];
        addSparks(hero.x + 6, hero.y + hero.h * 0.5, starColors[Math.floor(Math.random() * starColors.length)], 1);
      }

      // Update Blocks (headbutt from below OR stand on top!)
      for (let i = blocks.length - 1; i >= 0; i--) {
        const b = blocks[i];
        b.x -= speed * dtScale;
        if (b.bump > 0) b.bump = Math.max(0, b.bump - 1.2 * dtScale);

        const overlapX = hero.x + hero.w - 4 > b.x && hero.x + 4 < b.x + b.w;
        if (overlapX) {
          // Hit underside of block
          if (hero.vy < 0 && prevTop >= b.y + b.h - 8 && hero.y <= b.y + b.h) {
            hero.y = b.y + b.h;
            hero.vy = 1.6;
            b.bump = 11;
            if (!b.used) {
              b.used = true;
              if (b.hasStar) {
                soundFX.powerup();
                stars.push({
                  x: b.x + 4,
                  y: b.y - 26,
                  w: 24,
                  h: 24,
                  vx: 2.0,
                  vy: -6.2,
                });
                addPopup(b.x + 16, b.y - 12, 'STAR!', '#fde047');
                addSparks(b.x + 16, b.y, '#fde047', 12);
              } else {
                soundFX.coin();
                runCoins += 3;
                const pts = addScore(150);
                addPopup(b.x + 16, b.y - 12, `+${pts}`, '#fde047');
                addSparks(b.x + 16, b.y, '#facc15', 10);
              }
            } else {
              soundFX.bump();
            }
          } else if (hero.vy >= 0 && prevBottom <= b.y + 10 && hero.y + hero.h >= b.y) {
            // Land cleanly on top of block
            hero.y = b.y - hero.h;
            hero.vy = 0;
            hero.grounded = true;
            hero.jumpsLeft = 2;
          }
        }

        if (b.x + b.w < -40) blocks.splice(i, 1);
      }

      // Update bouncing Super Stars
      for (let i = stars.length - 1; i >= 0; i--) {
        const s = stars[i];
        s.x += (s.vx - speed * 0.45) * dtScale;
        s.vy += 0.36 * dtScale;
        s.y += s.vy * dtScale;
        if (s.y + s.h >= GROUND_Y) {
          s.y = GROUND_Y - s.h;
          s.vy = -7.6;
        }
        // Hero catches Super Star!
        if (
          hero.x < s.x + s.w && hero.x + hero.w > s.x &&
          hero.y < s.y + s.h && hero.y + hero.h > s.y
        ) {
          starTimer = 5.0;
          soundFX.starPower();
          const pts = addScore(250);
          addPopup(hero.x + 14, hero.y - 14, `STAR POWER +${pts}`, '#fde047');
          addSparks(hero.x + 14, hero.y + 14, '#fde047', 18);
          stars.splice(i, 1);
          continue;
        }
        if (s.x + s.w < -40 || s.x > W + 80) stars.splice(i, 1);
      }

      // Update collectible Coins
      for (let i = coins.length - 1; i >= 0; i--) {
        const c = coins[i];
        c.x -= speed * dtScale;
        c.spin += 0.18 * dtScale;
        const dx = (hero.x + hero.w / 2) - c.x;
        const dy = (hero.y + hero.h / 2) - c.y;
        if (dx * dx + dy * dy < 23 * 23) {
          runCoins += 1;
          const pts = addScore(50);
          soundFX.coin();
          addPopup(c.x, c.y - 10, `+${pts}`, '#fde047');
          addSparks(c.x, c.y, '#facc15', 5);
          coins.splice(i, 1);
          continue;
        }
        if (c.x < -30) coins.splice(i, 1);
      }

      // Update Enemies (429 Goombas & 20001 Fireballs)
      for (let i = enemies.length - 1; i >= 0; i--) {
        const e = enemies[i];
        if (e.squashed > 0) {
          e.x -= speed * dtScale;
          e.squashed -= dtScale;
          if (e.squashed <= 0) enemies.splice(i, 1);
          continue;
        }

        e.x -= (speed + e.vx) * dtScale;
        e.phase += 0.15 * dtScale;
        if (e.kind === '20001') {
          e.y = e.baseY + Math.sin(e.phase) * 14;
        }

        // Dodge bonus when cleanly jumping over a 20001 fireball
        if (!e.dodged && e.kind === '20001' && e.x + e.w < hero.x) {
          e.dodged = true;
          const pts = addScore(50);
          addPopup(hero.x + 12, hero.y - 10, `DODGE +${pts}`, '#38bdf8');
        }

        // Collision check (generous arcade hitbox)
        const hit =
          hero.x + 4 < e.x + e.w - 3 &&
          hero.x + hero.w - 4 > e.x + 3 &&
          hero.y + 3 < e.y + e.h - 2 &&
          hero.y + hero.h - 2 > e.y + 2;

        if (hit) {
          if (starTimer > 0) {
            // Star Power auto-KO!
            soundFX.stomp();
            const pts = addScore(300);
            if (e.kind === '429') recordStomp429();
            addPopup(e.x + 12, e.y - 12, `STAR KO! +${pts}`, '#fde047');
            addSparks(e.x + e.w / 2, e.y + e.h / 2, '#facc15', 16);
            enemies.splice(i, 1);
            continue;
          }

          if (e.kind === '429' && hero.vy > 0 && prevBottom <= e.y + e.h * 0.62) {
            // Stomp 429 Goomba!
            e.squashed = 22;
            hero.vy = -8.8;
            hero.jumpsLeft = 1;
            stompCombo = Math.min(10, stompCombo + 1);
            recordStomp429();
            const pts = addScore(200 * Math.min(3, 1 + (stompCombo - 1) * 0.25));
            soundFX.stomp();
            addPopup(e.x + 12, e.y - 14, `STOMP! +${pts}`, '#4ade80');
            addSparks(e.x + e.w / 2, e.y + e.h - 4, '#fb923c', 12);
            continue;
          }

          // Side/fireball hit -> Game Over!
          addSparks(hero.x + hero.w / 2, hero.y + hero.h / 2, '#ef4444', 18);
          triggerGameOver(e.kind);
          return;
        }

        if (e.x + e.w < -40) {
          if (e.kind === '429') stompCombo = 1;
          enemies.splice(i, 1);
        }
      }

      // Update floating popups & sparks
      for (let i = popups.length - 1; i >= 0; i--) {
        popups[i].y -= 0.9 * dtScale;
        popups[i].life -= dtScale;
        if (popups[i].life <= 0) popups.splice(i, 1);
      }
      for (let i = sparks.length - 1; i >= 0; i--) {
        const sp = sparks[i];
        sp.x += sp.vx * dtScale;
        sp.y += sp.vy * dtScale;
        sp.vy += 0.22 * dtScale;
        sp.life -= dtScale;
        if (sp.life <= 0) sparks.splice(i, 1);
      }

      updateHUD();
    }

    function drawPixelRect(x, y, w, h, color) {
      ctx.fillStyle = color;
      ctx.fillRect(Math.round(x), Math.round(y), Math.round(w), Math.round(h));
    }

    function renderFrame() {
      if (!ctx) return;
      const dark = document.documentElement.getAttribute('data-theme') === 'dark';

      // 1. Sky / Underground Castle Backdrop
      const grad = ctx.createLinearGradient(0, 0, 0, GROUND_Y);
      if (dark) {
        grad.addColorStop(0, '#090d22');
        grad.addColorStop(1, '#1a224d');
      } else {
        grad.addColorStop(0, '#38bdf8');
        grad.addColorStop(1, '#bae6fd');
      }
      ctx.fillStyle = grad;
      ctx.fillRect(0, 0, W, H);

      // 2. Parallax Clouds / Castle Stars + Hills + Decorative Warp Pipes
      if (dark) {
        for (let i = 0; i < 18; i++) {
          const sx = ((i * 97 - worldScroll * 0.15) % (W + 40) + (W + 40)) % (W + 40) - 20;
          const sy = 18 + (i * 43) % 130;
          const twinkle = (Math.sin(frameTick * 0.12 + i) > 0) ? 4 : 2;
          drawPixelRect(sx, sy, twinkle, twinkle, i % 3 === 0 ? '#fde047' : '#e2e8f0');
        }
        // Castle Brick Ceiling Frieze
        for (let x = -((worldScroll * 0.3) % 32); x < W; x += 32) {
          drawPixelRect(x, 0, 30, 12, '#1e293b');
          drawPixelRect(x, 12, 32, 2, '#475569');
        }
      } else {
        // Pixel clouds
        for (let i = 0; i < 4; i++) {
          const cx = ((i * 230 - worldScroll * 0.22) % (W + 140) + (W + 140)) % (W + 140) - 90;
          const cy = 28 + (i % 2) * 32;
          drawPixelRect(cx + 12, cy, 36, 14, '#ffffff');
          drawPixelRect(cx, cy + 8, 60, 14, '#ffffff');
          drawPixelRect(cx + 4, cy + 20, 52, 4, '#e0f2fe');
        }
      }

      // Rolling Mario Hills
      for (let i = 0; i < 5; i++) {
        const hx = ((i * 220 - worldScroll * 0.35) % (W + 220) + (W + 220)) % (W + 220) - 120;
        drawPixelRect(hx + 24, GROUND_Y - 48, 72, 48, dark ? '#14532d' : '#4ade80');
        drawPixelRect(hx + 8, GROUND_Y - 30, 104, 30, dark ? '#166534' : '#22c55e');
        drawPixelRect(hx + 34, GROUND_Y - 36, 12, 8, dark ? '#22c55e' : '#86efac');
      }

      // Background Warp Pipes
      for (let i = 0; i < 3; i++) {
        const px = ((i * 310 + 180 - worldScroll * 0.55) % (W + 260) + (W + 260)) % (W + 260) - 80;
        const ph = 34 + (i % 2) * 16;
        drawPixelRect(px - 4, GROUND_Y - ph, 40, 12, '#14532d');
        drawPixelRect(px - 2, GROUND_Y - ph + 2, 36, 8, '#22c55e');
        drawPixelRect(px + 2, GROUND_Y - ph + 2, 6, 8, '#86efac');
        drawPixelRect(px, GROUND_Y - ph + 12, 32, ph - 12, '#14532d');
        drawPixelRect(px + 2, GROUND_Y - ph + 12, 28, ph - 12, '#16a34a');
        drawPixelRect(px + 5, GROUND_Y - ph + 12, 5, ph - 12, '#4ade80');
      }

      // 3. Mario Brick Ground
      drawPixelRect(0, GROUND_Y, W, 6, dark ? '#f59e0b' : '#22c55e');
      drawPixelRect(0, GROUND_Y + 6, W, H - GROUND_Y - 6, dark ? '#1e293b' : '#9a3412');
      const brickW = 32;
      const offset = worldScroll % brickW;
      for (let x = -offset; x < W + brickW; x += brickW) {
        drawPixelRect(x + 2, GROUND_Y + 8, brickW - 4, 18, dark ? '#334155' : '#c2410c');
        drawPixelRect(x + 2, GROUND_Y + 8, brickW - 4, 3, dark ? '#475569' : '#fb923c');
        drawPixelRect(x - 14, GROUND_Y + 30, brickW - 4, 18, dark ? '#273449' : '#b45309');
      }

      // 4. Floating ? Question Blocks & Bricks
      for (const b of blocks) {
        const by = b.y - b.bump;
        if (b.isBrick) {
          drawPixelRect(b.x, by, b.w, b.h, '#431407');
          drawPixelRect(b.x + 2, by + 2, 12, 12, '#ea580c');
          drawPixelRect(b.x + 16, by + 2, 14, 12, '#ea580c');
          drawPixelRect(b.x + 2, by + 16, 18, 14, '#c2410c');
          drawPixelRect(b.x + 22, by + 16, 8, 14, '#c2410c');
          drawPixelRect(b.x + 2, by + 2, 12, 2, '#fdba74');
          drawPixelRect(b.x + 16, by + 2, 14, 2, '#fdba74');
        } else if (b.used) {
          drawPixelRect(b.x, by, b.w, b.h, '#451a03');
          drawPixelRect(b.x + 2, by + 2, b.w - 4, b.h - 4, '#92400e');
          drawPixelRect(b.x + 4, by + 4, 3, 3, '#451a03');
          drawPixelRect(b.x + b.w - 7, by + 4, 3, 3, '#451a03');
          drawPixelRect(b.x + 4, by + b.h - 7, 3, 3, '#451a03');
          drawPixelRect(b.x + b.w - 7, by + b.h - 7, 3, 3, '#451a03');
        } else {
          drawPixelRect(b.x, by, b.w, b.h, '#78350f');
          drawPixelRect(b.x + 2, by + 2, b.w - 4, b.h - 4, '#f59e0b');
          drawPixelRect(b.x + 2, by + 2, b.w - 4, 4, '#fde047');
          drawPixelRect(b.x + 4, by + 4, 3, 3, '#78350f');
          drawPixelRect(b.x + b.w - 7, by + 4, 3, 3, '#78350f');
          drawPixelRect(b.x + 4, by + b.h - 7, 3, 3, '#78350f');
          drawPixelRect(b.x + b.w - 7, by + b.h - 7, 3, 3, '#78350f');
          // Crisp pixel ?
          drawPixelRect(b.x + 11, by + 7, 10, 3, '#fffbeb');
          drawPixelRect(b.x + 9, by + 10, 4, 4, '#fffbeb');
          drawPixelRect(b.x + 18, by + 10, 4, 6, '#fffbeb');
          drawPixelRect(b.x + 14, by + 15, 5, 4, '#fffbeb');
          drawPixelRect(b.x + 14, by + 22, 4, 4, '#fffbeb');
        }
      }

      // 5. Collectible Golden Coins
      for (const c of coins) {
        const w = Math.max(4, Math.round(Math.abs(Math.cos(c.spin)) * 16));
        const cx = Math.round(c.x - w / 2);
        const cy = Math.round(c.y - 9);
        drawPixelRect(cx - 1, cy - 1, w + 2, 20, '#78350f');
        drawPixelRect(cx, cy, w, 18, '#facc15');
        if (w >= 8) {
          drawPixelRect(cx + 2, cy + 2, 2, 12, '#fef9c3');
          drawPixelRect(cx + w - 4, cy + 2, 2, 14, '#d97706');
        }
      }

      // 6. Bouncing Super Stars
      for (const s of stars) {
        const pulse = Math.floor(frameTick / 4) % 2 === 0;
        drawPixelRect(s.x + 8, s.y, 8, 22, pulse ? '#fde047' : '#fef08a');
        drawPixelRect(s.x, s.y + 7, 24, 8, pulse ? '#facc15' : '#fde047');
        drawPixelRect(s.x + 4, s.y + 4, 16, 16, '#facc15');
        drawPixelRect(s.x + 8, s.y + 9, 2, 5, '#1e1b18');
        drawPixelRect(s.x + 14, s.y + 9, 2, 5, '#1e1b18');
      }

      // 7. Enemies: 429 Goomba & 20001 Fireball
      for (const e of enemies) {
        if (e.kind === '429') {
          if (e.squashed > 0) {
            drawPixelRect(e.x - 2, GROUND_Y - 10, e.w + 4, 10, '#78350f');
            drawPixelRect(e.x + 2, GROUND_Y - 8, e.w - 4, 6, '#b45309');
          } else {
            const step = Math.floor(e.phase) % 2 === 0 ? 0 : 2;
            // Goomba brown dome
            drawPixelRect(e.x + 6, e.y, 18, 4, '#7c2d12');
            drawPixelRect(e.x + 2, e.y + 4, 26, 8, '#b45309');
            drawPixelRect(e.x, e.y + 10, 30, 10, '#9a3412');
            // Angry eyebrows & pixel eyes
            drawPixelRect(e.x + 6, e.y + 10, 5, 6, '#fffbeb');
            drawPixelRect(e.x + 19, e.y + 10, 5, 6, '#fffbeb');
            drawPixelRect(e.x + 8, e.y + 12, 3, 4, '#111827');
            drawPixelRect(e.x + 19, e.y + 12, 3, 4, '#111827');
            drawPixelRect(e.x + 5, e.y + 8, 7, 2, '#111827');
            drawPixelRect(e.x + 18, e.y + 8, 7, 2, '#111827');
            // Stem & waddling feet
            drawPixelRect(e.x + 8, e.y + 20, 14, 5, '#fde68a');
            drawPixelRect(e.x + 3 + step, e.y + 25, 9, 5, '#451a03');
            drawPixelRect(e.x + 18 - step, e.y + 25, 9, 5, '#451a03');
            // Crisp '429' label pill above head
            drawPixelRect(e.x + 1, e.y - 14, 28, 12, '#dc2626');
            ctx.fillStyle = '#ffffff';
            ctx.font = 'bold 9px "PressStart2P", monospace';
            ctx.textAlign = 'center';
            ctx.fillText('429', Math.round(e.x + 15), Math.round(e.y - 5));
          }
        } else {
          // 20001 Risk-Control Fireball
          const flicker = Math.floor(frameTick / 3) % 2 === 0;
          // Flame tail
          drawPixelRect(e.x + 24, e.y + 6, 12, 12, flicker ? '#9333ea' : '#f97316');
          drawPixelRect(e.x + 32, e.y + 9, 8, 6, '#facc15');
          // Core orb
          drawPixelRect(e.x + 2, e.y + 2, 24, 22, '#7e22ce');
          drawPixelRect(e.x + 4, e.y + 4, 20, 18, flicker ? '#f97316' : '#ef4444');
          drawPixelRect(e.x + 8, e.y + 8, 12, 10, '#fde047');
          // '20001' badge
          drawPixelRect(e.x - 6, e.y - 14, 42, 12, '#6b21a8');
          ctx.fillStyle = '#fef08a';
          ctx.font = 'bold 8px "PressStart2P", monospace';
          ctx.textAlign = 'center';
          ctx.fillText('20001', Math.round(e.x + 15), Math.round(e.y - 5));
        }
      }

      // 8. Coin-Hero (with Mario Red Cap & Star Power Rainbow Aura!)
      if (hero) {
        const hx = Math.round(hero.x);
        const hy = Math.round(hero.y);
        const rainbowColors = ['#facc15', '#4ade80', '#38bdf8', '#f43f5e', '#c084fc'];
        const bodyGold = starTimer > 0
          ? rainbowColors[Math.floor(frameTick / 3) % rainbowColors.length]
          : '#facc15';

        if (starTimer > 0) {
          ctx.save();
          ctx.globalAlpha = 0.35;
          drawPixelRect(hx - 4, hy - 4, hero.w + 8, hero.h + 8, bodyGold);
          ctx.restore();
        }

        // Red Mario Cap
        drawPixelRect(hx + 4, hy, 20, 6, '#dc2626');
        drawPixelRect(hx + 2, hy + 4, 26, 4, '#ef4444');
        drawPixelRect(hx + 12, hy + 1, 5, 4, '#fffbeb');
        // Golden Coin Body
        drawPixelRect(hx + 2, hy + 8, 24, 16, '#78350f');
        drawPixelRect(hx + 4, hy + 9, 20, 14, bodyGold);
        drawPixelRect(hx + 6, hy + 10, 4, 8, '#fef9c3');
        // Cute Pixel Eyes
        drawPixelRect(hx + 14, hy + 11, 3, 5, '#111827');
        drawPixelRect(hx + 20, hy + 11, 3, 5, '#111827');
        // Running Legs
        const legSwing = hero.grounded ? Math.round(Math.sin(hero.runPhase) * 4) : 3;
        drawPixelRect(hx + 6 + legSwing, hy + 24, 7, 6, '#1d4ed8');
        drawPixelRect(hx + 16 - legSwing, hy + 24, 7, 6, '#1e40af');
      }

      // 9. Sparks & Floating Arcade Score Popups
      for (const sp of sparks) {
        drawPixelRect(sp.x, sp.y, sp.size, sp.size, sp.color);
      }
      ctx.textAlign = 'center';
      ctx.font = 'bold 10px "PressStart2P", monospace';
      for (const p of popups) {
        ctx.save();
        ctx.globalAlpha = Math.max(0, Math.min(1, p.life / 30));
        ctx.fillStyle = '#111827';
        ctx.fillText(p.text, Math.round(p.x) + 1, Math.round(p.y) + 1);
        ctx.fillStyle = p.color;
        ctx.fillText(p.text, Math.round(p.x), Math.round(p.y));
        ctx.restore();
      }
    }

    function loop(ts) {
      if (!running || !open) {
        rafId = null;
        return;
      }
      const dt = Math.min(50, Math.max(4, ts - lastTs));
      lastTs = ts;
      update(dt);
      renderFrame();
      if (running && open) {
        rafId = requestAnimationFrame(loop);
      }
    }

    function bindGameEvents() {
      const stage = $('coinRushStageWrap');
      if (stage) {
        stage.addEventListener('pointerdown', (e) => {
          if (e.target.closest('button')) return;
          doJump();
        });
        stage.addEventListener('pointerup', () => cutJump());
      }
      $('btnRushStart')?.addEventListener('click', (e) => {
        e.stopPropagation();
        startRun();
      });
      $('btnRushJump')?.addEventListener('pointerdown', (e) => {
        e.preventDefault();
        doJump();
      });
      $('btnRushJump')?.addEventListener('pointerup', () => cutJump());
      $('btnRushRestart')?.addEventListener('click', () => startRun());
      $('closeCoinRushModal')?.addEventListener('click', closeModal);
      $('coinRushModal')?.addEventListener('click', (e) => {
        if (e.target === $('coinRushModal')) closeModal();
      });

      window.addEventListener('keydown', (e) => {
        if (!open) return;
        if (e.code === 'Space' || e.code === 'ArrowUp' || e.code === 'KeyW') {
          e.preventDefault();
          if (!e.repeat) doJump();
        } else if (e.code === 'KeyR') {
          e.preventDefault();
          startRun();
        }
      });
      window.addEventListener('keyup', (e) => {
        if (!open) return;
        if (e.code === 'Space' || e.code === 'ArrowUp' || e.code === 'KeyW') {
          cutJump();
        }
      });
    }

    return {
      open: openModal,
      close: closeModal,
      isOpen: () => open,
      renderIdleFrame: () => { if (open && !running) renderFrame(); },
      syncTieInBadges,
      bindGameEvents,
    };
  })();

  // =========================================================================
  // 7. Floating Interactive Coin-Mascot Buddy
  // =========================================================================
  function buildMascotLines() {
    const ov = state.overview;
    const lines = [];
    const todayCNY = Number(ov?.today?.saved_cny || 0);
    const totalCNY = Number(ov?.cumulative?.saved_cny || 0);
    const radarCount = (state.radarCache?.models || []).length;
    const healthyTotal = (ov?.tiers || []).reduce((acc, t) => acc + (t.healthy || 0), 0);
    const keyedProviders = state.providers.filter((p) => p.has_api_key || p.vendor !== 'local-lan');

    if (todayCNY > 0) {
      lines.push(`刚帮多端 AI 工具省下 ¥${todayCNY.toFixed(2)}，累计 ¥${totalCNY.toFixed(2)}，继续白嫖！`);
    }
    if (radarCount > 0) {
      lines.push(`OpenRouter 雷达扫到 ${radarCount} 个免费模型，快去免费雷达收编！`);
    }
    if (healthyTotal === 0 || keyedProviders.length === 0) {
      lines.push('当前还没加免费 Key 哦，点上方「免费额度雷达」3 分钟开张！');
    }
    if (ov?.strict_zero_cost) {
      lines.push('WORLD 0-¥ 零成本铁闸已锁死，绝对不花一分冤枉钱！');
    } else {
      lines.push('现在是 WORLD ∞ 降级续跑模式，点击 HUD 里的 WORLD 徽章可随时切回零元铁闸！');
    }
    const localNode = findLocalLLMProvider();
    if (localNode) {
      const st = localNode.runtime?.health_status;
      if (st === 'busy' || (localNode.runtime?.active_concurrency || 0) > 0) {
        lines.push('本地算力 1P 正在全力输出中，T3 体力池稳稳兜底！');
      } else if (st === 'healthy') {
        lines.push('本地算力 1P 空闲待命，高频任务零成本白嫖走起！');
      }
    }
    lines.push('等任务跑完无聊？戳一下中间的 3 连砖块，或点「摸鱼冲刺」踩扁 429！');
    return lines;
  }

  function updateMascotBubble(advance = false) {
    const lines = buildMascotLines();
    if (!lines.length) return;
    if (advance) {
      state.mascotTipIdx = (state.mascotTipIdx + 1) % lines.length;
    } else if (state.mascotTipIdx >= lines.length) {
      state.mascotTipIdx = 0;
    }
    $('mascotBubbleText').textContent = lines[state.mascotTipIdx];
  }

  function clickMascot() {
    if (state.mascotMinimized) {
      state.mascotMinimized = false;
      localStorage.setItem('llmhub_mascot_min', '0');
      $('mascotBuddy').classList.remove('minimized');
    }
    const btn = $('btnMascotClick');
    btn.classList.remove('hop');
    void btn.offsetWidth;
    btn.classList.add('hop');
    soundFX.coin();
    spawnFloatingPop('mascotPopHost', '+1', 'coin');
    const rect = btn.getBoundingClientRect();
    fxEngine.spawnBurst(rect.left + rect.width / 2, rect.top + 8, 10, 'coins');
    updateMascotBubble(true);
  }

  // =========================================================================
  // 8. Route Progress Bar, Coin Splash & Standard Toasts
  // =========================================================================
  let progressTimer = null;
  function startProgress() {
    const bar = $('routeProgress');
    clearTimeout(progressTimer);
    bar.classList.add('active');
    bar.style.width = '34%';
    progressTimer = setTimeout(() => { bar.style.width = '78%'; }, 150);
  }
  function endProgress() {
    const bar = $('routeProgress');
    clearTimeout(progressTimer);
    bar.style.width = '100%';
    progressTimer = setTimeout(() => {
      bar.classList.remove('active');
      bar.style.width = '0%';
    }, 240);
  }

  function showCoinSplash(lines, subText) {
    const splash = $('coinSplash');
    const copy = $('splashCopy');
    const fill = $('splashBarFill');
    const pct = $('splashPct');
    const sub = $('splashSub');
    splash.classList.remove('fade-out');
    if (subText) sub.textContent = subText;
    copy.textContent = lines[0] || '正在热身省钱管道… 汇聚全球免费额度';
    fill.style.width = '24%';
    if (pct) pct.textContent = '24%';

    const timers = [];
    if (lines[1]) {
      timers.push(setTimeout(() => {
        copy.textContent = lines[1];
        fill.style.width = '68%';
        if (pct) pct.textContent = '68%';
      }, 420));
    }
    if (lines[2]) {
      timers.push(setTimeout(() => {
        copy.textContent = lines[2];
        fill.style.width = '100%';
        if (pct) pct.textContent = '100%';
      }, 880));
    }
    return () => {
      timers.forEach(clearTimeout);
      fill.style.width = '100%';
      if (pct) pct.textContent = '100%';
      setTimeout(() => splash.classList.add('fade-out'), 210);
    };
  }

  function toast(msg, kind = 'gold', iconName = null) {
    const stack = $('toastStack');
    const el = document.createElement('div');
    el.className = `toast ${kind}`;
    const defaultIcon = kind === 'ok' ? 'check' : kind === 'err' ? 'cross' : 'coin';
    const ico = iconName || defaultIcon;
    el.innerHTML = `${pxIcon(ico, 16)}<span>${esc(msg)}</span>`;
    stack.appendChild(el);
    setTimeout(() => {
      el.style.opacity = '0';
      el.style.transition = 'opacity 0.25s ease';
      setTimeout(() => el.remove(), 260);
    }, 3200);
  }

  // =========================================================================
  // 9. API Helper & Formatters
  // =========================================================================
  async function api(path, opts = {}) {
    startProgress();
    try {
      const res = await fetch(path, {
        headers: { 'Content-Type': 'application/json', ...(opts.headers || {}) },
        ...opts,
      });
      const text = await res.text();
      let data = {};
      try { data = text ? JSON.parse(text) : {}; } catch (_) { data = { raw: text }; }
      if (!res.ok) {
        throw new Error(data.error?.message || data.error || `HTTP ${res.status}`);
      }
      return data;
    } finally {
      endProgress();
    }
  }

  function fmtNum(n) {
    if (!n) return '0';
    if (n >= 1_000_000) return (n / 1_000_000).toFixed(2) + 'M';
    if (n >= 10_000) return (n / 1_000).toFixed(1) + 'K';
    return Number(n).toLocaleString('en-US');
  }
  function fmtCountdown(sec) {
    if (!sec || sec <= 0) return '即将重置';
    const h = Math.floor(sec / 3600);
    const m = Math.floor((sec % 3600) / 60);
    return `${h}小时 ${String(m).padStart(2, '0')}分后重置`;
  }
  function fmtDurationShort(sec) {
    if (!sec || sec <= 0) return '已到期';
    const d = Math.floor(sec / 86400);
    const h = Math.floor((sec % 86400) / 3600);
    const m = Math.floor((sec % 3600) / 60);
    if (d > 0) return `${d}天${h}小时`;
    if (h > 0) return `${h}小时${m}分`;
    return `${Math.max(1, m)}分钟`;
  }
  function toDateTimeLocalValue(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }
  function fmtUptime(sec) {
    if (sec < 60) return `${sec}s`;
    if (sec < 3600) return `${Math.floor(sec / 60)}m ${sec % 60}s`;
    const h = Math.floor(sec / 3600);
    const m = Math.floor((sec % 3600) / 60);
    return `${h}h ${m}m`;
  }
  function fmtTime(iso) {
    if (!iso) return '-';
    const d = new Date(iso);
    return d.toLocaleTimeString('zh-CN', { hour12: false });
  }
  function esc(str) {
    return String(str ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  function findLocalLLMProvider() {
    return state.providers.find(
      (p) => p.tier === 't3' && (
        (p.vendor || '').toLowerCase().includes('local')
        || (p.vendor || '').toLowerCase().includes('ollama')
        || (p.vendor || '').toLowerCase().includes('lmstudio')
        || (p.base_url || '').includes('127.0.0.1')
        || (p.base_url || '').includes('localhost')
      )
    ) || state.providers.find(
      (p) => (p.vendor || '').toLowerCase().includes('local') || (p.vendor || '').toLowerCase().includes('ollama')
    );
  }

  function classifyClientBucket(name) {
    const low = String(name || 'Local').toLowerCase();
    if (low === 'local' || low === 'playground') return 'local';
    if (low.includes('cursor') || low.includes('cline') || low.includes('chat') || low.includes('ide') || low.includes('windsurf') || low.includes('continue') || low.includes('cherry')) {
      return 'apps';
    }
    return 'agents';
  }

  // =========================================================================
  // 10. Tab Navigation
  // =========================================================================
  function switchTab(tab, playSfx = true) {
    const changed = state.activeTab !== tab;
    state.activeTab = tab;
    document.querySelectorAll('.nav-tab').forEach((btn) => {
      btn.classList.toggle('active', btn.dataset.tab === tab);
    });
    document.querySelectorAll('.tab-panel').forEach((sec) => {
      sec.classList.toggle('active', sec.id === `tab-${tab}`);
    });
    if (tab === 'connect') {
      renderConnectSnippets();
      loadArtexStatus(true);
    }
    if (tab === 'radar' && !state.templatesPingedOnce) {
      state.templatesPingedOnce = true;
      pingTemplates(true);
    }
    if (changed && playSfx) soundFX.pipe();
  }

  // =========================================================================
  // 11. Data Loaders
  // =========================================================================
  async function loadAll(quiet = false) {
    try {
      const [ov, provs, radarData, st] = await Promise.all([
        api('/api/overview'),
        api('/api/providers'),
        api('/api/radar/templates'),
        api('/api/settings'),
      ]);

      // Track live new free requests -> bump COMBO & subtle coin ding
      const newFree = Number(ov.today?.free_requests || 0);
      if (state.lastFreeReqs !== null && newFree > state.lastFreeReqs) {
        bumpCombo(newFree - state.lastFreeReqs);
        soundFX.coin();
      }
      state.lastFreeReqs = newFree;

      state.overview = ov;
      state.providers = provs.providers || [];
      state.templates = radarData.templates || [];
      state.promos = radarData.promos || [];
      state.radarCache = radarData.openrouter_free || { models: [] };
      state.openrouterKeySet = !!radarData.openrouter_key_set;
      state.settings = st;

      renderOverview();
      renderPromos();
      renderRadar();
      renderPool();
      renderConnectSnippets();
      updateMascotBubble(false);
      if (coinRush.isOpen()) coinRush.syncTieInBadges();

      // Evaluate achievements (silent on initial boot so existing state doesn't spam toasts)
      evaluateAchievements(!state.bootEvaluated);
      state.bootEvaluated = true;
    } catch (e) {
      if (!quiet) {
        soundFX.bump();
        toast(`加载状态失败：${e.message}`, 'err', 'cross');
      }
    }
  }

  // =========================================================================
  // 12. Render Overview, HUD & Warp-Pipe Live Flow Visualizer
  // =========================================================================
  function renderWarpPipes(ov) {
    const fx = ov.fx_rate_cny || 7.25;
    const byClient = ov.today?.by_client || {};
    let agentsReqs = 0, agentsSaved = 0;
    let appsReqs = 0, appsSaved = 0;
    let localReqs = 0;
    const agentNames = [];
    const appNames = [];
    Object.entries(byClient).forEach(([name, stats]) => {
      const bucket = classifyClientBucket(name);
      const reqs = stats?.requests || 0;
      const saved = stats?.saved_usd || 0;
      if (bucket === 'local') {
        localReqs += reqs;
      } else if (bucket === 'apps') {
        appsReqs += reqs;
        appsSaved += saved;
        if (reqs > 0) appNames.push(name);
      } else {
        agentsReqs += reqs;
        agentsSaved += saved;
        if (reqs > 0) agentNames.push(name);
      }
    });

    if ($('pipeAgentsCount')) $('pipeAgentsCount').textContent = fmtNum(agentsReqs);
    if ($('pipeAgentsSaved')) $('pipeAgentsSaved').textContent = `¥${(agentsSaved * fx).toFixed(2)}`;
    if ($('pipeAgentsClients')) $('pipeAgentsClients').textContent = agentNames.length > 0 ? agentNames.slice(0, 3).join(' · ') : 'Claude Code · Aider · Agents';
    if ($('pipeAppsCount')) $('pipeAppsCount').textContent = fmtNum(appsReqs);
    if ($('pipeAppsSaved')) $('pipeAppsSaved').textContent = `¥${(appsSaved * fx).toFixed(2)}`;
    if ($('pipeAppsClients')) $('pipeAppsClients').textContent = appNames.length > 0 ? appNames.slice(0, 3).join(' · ') : 'Cursor · Cline · Chat Apps';
    if ($('pipeLocalCount')) $('pipeLocalCount').textContent = `${fmtNum(localReqs)} 次`;

    $('pipeHubPort').textContent = `:${ov.port || window.location.port || 8790}`;
    $('pipeHubReqs').textContent = `${fmtNum(ov.today?.requests || 0)} req`;
    $('pipeHubTokens').textContent = `${fmtNum(ov.today?.tokens || 0)} tok`;

    const tiers = ov.tiers || [];
    const tierMap = {};
    tiers.forEach((t) => { tierMap[t.tier] = t; });

    const tierConfigs = [
      { key: 't1', healthId: 'pipeT1Health', barId: 'pipeT1Bar', strokeId: 'pipeStrokeT1', orbId: 'orbT1' },
      { key: 't2', healthId: 'pipeT2Health', barId: 'pipeT2Bar', strokeId: 'pipeStrokeT2', orbId: 'orbT2' },
      { key: 't3', healthId: 'pipeT3Health', barId: 'pipeT3Bar', strokeId: 'pipeStrokeT3', orbId: 'orbT3' },
    ];

    tierConfigs.forEach((cfg) => {
      const t = tierMap[cfg.key] || { healthy: 0, enabled: 0, daily_used_rpd: 0, daily_limit_rpd: 0 };
      const pct = t.daily_limit_rpd > 0
        ? Math.max(0, 100 - Math.min(100, Math.round((t.daily_used_rpd / t.daily_limit_rpd) * 100)))
        : (t.healthy > 0 ? 100 : 0);
      const healthEl = $(cfg.healthId);
      if (healthEl) {
        healthEl.textContent = `${t.healthy}/${t.enabled} 在线`;
        healthEl.className = `badge tabular-nums ${t.healthy > 0 ? 'badge-green' : 'badge-orange'}`;
      }
      const barEl = $(cfg.barId);
      if (barEl) barEl.style.width = `${t.healthy === 0 ? 0 : Math.max(8, pct)}%`;

      const strokeEl = $(cfg.strokeId);
      if (strokeEl) strokeEl.classList.toggle('inactive', t.healthy === 0);
      const orbEl = $(cfg.orbId);
      if (orbEl) orbEl.style.display = t.healthy > 0 ? '' : 'none';
    });

    // Local LLM 1P status indicator
    const localNode = findLocalLLMProvider();
    const pill = $('localLlmStatusPill');
    if (pill) {
      if (!localNode) {
        pill.textContent = '本地未配置';
        pill.className = 'qwen-1p-pill off';
      } else {
        const st = localNode.runtime?.health_status || 'healthy';
        const busy = st === 'busy' || (localNode.runtime?.active_concurrency || 0) > 0;
        if (!localNode.enabled || st === 'disabled') {
          pill.textContent = '本地算力已停用';
          pill.className = 'qwen-1p-pill off';
        } else if (busy) {
          pill.textContent = '本地 1P · 忙碌';
          pill.className = 'qwen-1p-pill busy';
        } else if (st === 'healthy') {
          pill.textContent = '本地 1P · 空闲';
          pill.className = 'qwen-1p-pill';
        } else {
          pill.textContent = '本地 1P · 冷却中';
          pill.className = 'qwen-1p-pill busy';
        }
      }
    }
  }

  function renderOverview() {
    const ov = state.overview;
    if (!ov) return;

    const todayCNY = Number(ov.today?.saved_cny || 0);
    const todayUSD = Number(ov.today?.saved_usd || 0);
    const totalCNY = Number(ov.cumulative?.saved_cny || 0);

    $('gatewayAddrBadge').textContent = ov.addr || window.location.host;

    // Animated rolling money counters (Hero Vault + Arcade HUD)
    animateValue($('todaySavedCNY'), state.lastSavedCNY, todayCNY, '', 2);
    animateValue($('hudCoinsSaved'), state.lastSavedCNY, todayCNY, '¥', 2);
    animateValue($('totalSavedCNY'), state.lastTotalSavedCNY, totalCNY, '', 2);
    state.lastSavedCNY = todayCNY;
    state.lastTotalSavedCNY = totalCNY;

    $('todaySavedUSD').textContent = todayUSD.toFixed(3);
    $('hudCoinsUSD').textContent = `$${todayUSD.toFixed(3)}`;
    $('todayReqs').textContent = fmtNum(ov.today?.requests || 0);
    $('todayTokens').textContent = fmtNum(ov.today?.tokens || 0);
    $('uptimeVal').textContent = fmtUptime(ov.uptime_sec || 0);
    $('poolTabCount').textContent = state.providers.length;
    $('radarTabCount').textContent = (state.radarCache.models || []).length;

    const strict = !!ov.strict_zero_cost;
    $('strictZeroCostToggle').checked = strict;
    $('zeroCostBox').classList.toggle('strict-on', strict);
    $('zeroCostDesc').textContent = strict
      ? '当前：严格零成本（绝不路由到付费节点，免费耗尽时返回 429 与最早重置时间）'
      : '当前：降级续跑（优先免费池，耗尽时自动跨档兜底保持任务不断流）';

    // Sync HUD WORLD Indicator Pill
    const worldBtn = $('btnWorldMode');
    worldBtn.classList.toggle('world-strict', strict);
    $('worldModeText').textContent = strict ? 'WORLD 0-¥ · 零成本铁闸' : 'WORLD ∞ · 降级续跑';

    // Render Warp-Pipe Live Flow Visualizer
    renderWarpPipes(ov);

    // Client attribution cards (dynamic top clients with clean defaults)
    const byClient = ov.today?.by_client || {};
    const defaultClients = ['Claude Code', 'Cursor', 'Local'];
    const dynamicClients = Object.keys(byClient).filter((c) => !defaultClients.includes(c) && (byClient[c]?.requests || 0) > 0);
    const clients = [...defaultClients, ...dynamicClients].slice(0, 6);
    const presetLabels = {
      'Claude Code': { icon: 'pipe', title: 'Claude Code / AI Agents', badge: 'Anthropic + OpenAI', cls: 'badge-gold' },
      Cursor: { icon: 'radar', title: 'Cursor / IDE & Chat Apps', badge: 'OpenAI 主通道', cls: 'badge-blue' },
      Local: { icon: 'gamepad', title: '本地脚本 / Playground', badge: '通用接入', cls: 'badge-neutral' },
    };
    $('clientGrid').innerHTML = clients.map((c) => {
      const s = byClient[c] || { requests: 0, total_tokens: 0, saved_usd: 0 };
      const cny = (s.saved_usd || 0) * (ov.fx_rate_cny || 7.25);
      const info = presetLabels[c] || {
        icon: classifyClientBucket(c) === 'apps' ? 'radar' : 'pipe',
        title: c,
        badge: '自定义接入',
        cls: classifyClientBucket(c) === 'apps' ? 'badge-blue' : 'badge-gold',
      };
      return `
        <div class="client-card">
          <div class="client-head">
            <span class="client-name">${pxIcon(info.icon, 16)}<span>${esc(info.title)}</span></span>
            <span class="badge ${info.cls}">${esc(info.badge)}</span>
          </div>
          <div class="client-stats-row">
            <div class="cs-item"><div class="cs-lbl">今日请求</div><div class="cs-val tabular-nums">${fmtNum(s.requests)}</div></div>
            <div class="cs-item"><div class="cs-lbl">消耗 Token</div><div class="cs-val tabular-nums">${fmtNum(s.total_tokens)}</div></div>
            <div class="cs-item"><div class="cs-lbl">已省金额</div><div class="cs-val tabular-nums" style="color:var(--gold-600)">¥${cny.toFixed(2)}</div></div>
          </div>
        </div>
      `;
    }).join('');

    // Tier health cards with Arcade HP/MP Bars
    const tierIcons = { t1: 'star', t2: 'mushroom', t3: 'coin' };
    const tiers = ov.tiers || [];
    $('tierGrid').innerHTML = tiers.map((t) => {
      const pct = t.daily_limit_rpd > 0 ? Math.min(100, Math.round((t.daily_used_rpd / t.daily_limit_rpd) * 100)) : 0;
      const remainPct = t.daily_limit_rpd > 0 ? Math.max(0, 100 - pct) : (t.healthy > 0 ? 100 : 0);
      let fillCls = 'green';
      if (t.healthy === 0) fillCls = 'danger';
      else if (remainPct < 25) fillCls = 'warn';
      const healthBadge = t.healthy > 0
        ? `<span class="badge badge-green">HP 健康 ${t.healthy}/${t.enabled}</span>`
        : `<span class="badge badge-orange">无可用 (${t.total})</span>`;
      const quotaText = t.has_unlimited && t.daily_limit_rpd === 0
        ? `今日已用 ${t.daily_used_rpd} 次 · 无限额节点`
        : `日额度已用 ${t.daily_used_rpd} / ${t.daily_limit_rpd || 0}${t.has_unlimited ? ' (+无限)' : ''}`;
      return `
        <div class="tier-card">
          <div class="tier-top">
            <div>
              <div class="tier-title">${pxIcon(tierIcons[t.tier] || 'coin', 16)}<span>${esc(t.label)}</span></div>
              <div class="tier-sub">${esc(t.subtitle)}</div>
            </div>
            ${healthBadge}
          </div>
          <div class="progress-track">
            <div class="progress-fill ${fillCls}" style="width: ${t.healthy === 0 ? 0 : Math.max(6, remainPct)}%"></div>
          </div>
          <div class="tier-foot tabular-nums">
            <span>${esc(quotaText)}</span>
            <span>${t.next_reset_in_sec > 0 ? fmtCountdown(t.next_reset_in_sec) : `工具节点 ${t.tool_capable}`}</span>
          </div>
        </div>
      `;
    }).join('');

    // Show Cold-Start Onboarding banner when pool is empty
    const onboardCard = $('emptyPoolOnboardCard');
    if (onboardCard) {
      onboardCard.classList.toggle('hidden', state.providers.length > 0);
    }

    // Recent logs with expandable failover trace
    renderRecentLogs(ov.recent_logs || [], ov.fx_rate_cny || 7.25);
  }

  function formatAttemptOutcome(a) {
    if (a.outcome === 'ok') return `${a.status_code || 200} OK`;
    if (a.outcome === 'rate_limited') return `${a.status_code || 429} 限流跳过`;
    if (a.outcome === 'content_policy') return '风控切厂';
    if (a.outcome === 'auth_error') return `${a.status_code || 401} 鉴权失败`;
    if (a.outcome === 'quota_exhausted') return '日额耗尽';
    return a.status_code ? `HTTP ${a.status_code}` : '连接异常';
  }

  function renderRecentLogs(logs, fxRate) {
    const tbody = $('recentLogsBody');
    if (!tbody) return;
    if (!logs || logs.length === 0) {
      tbody.innerHTML = '<tr><td colspan="7" class="empty-cell">暂无调用记录，可前往「快速接入 &amp; 试跑」发送第一条请求。</td></tr>';
      return;
    }

    tbody.innerHTML = logs.map((l) => {
      const ok = l.status >= 200 && l.status < 300;
      const savedCNY = (l.saved_usd || 0) * (fxRate || 7.25);
      const attempts = Array.isArray(l.attempts) ? l.attempts : [];
      const hasTrace = attempts.length > 0;
      const expanded = hasTrace && state.expandedLogIds.has(l.id);
      const downgradeTag = l.downgraded && l.requested_tier && l.actual_tier
        ? ` <span class="badge badge-orange" title="自动跨档降级续跑">${esc(l.requested_tier.toUpperCase())}→${esc(l.actual_tier.toUpperCase())}</span>`
        : '';
      const traceHint = attempts.length > 1
        ? ` <span class="badge badge-blue">轨迹 ${attempts.length}步</span>`
        : '';
      const statusBadge = ok
        ? `<span class="badge badge-green">${l.status} OK${l.failover_count > 0 ? ` · 切换${l.failover_count}` : ''}</span>`
        : `<span class="badge badge-red" title="${esc(l.error || '')}">${l.status || 'ERR'}</span>`;

      let traceRow = '';
      if (expanded) {
        const steps = attempts.map((a) => {
          const isOk = a.outcome === 'ok';
          const lat = a.latency_ms ? ` · ${a.latency_ms}ms` : '';
          return `<span class="trace-step ${isOk ? 'ok' : 'fail'}" title="${esc(a.error || '')}">${pxIcon(isOk ? 'check' : 'cross', 11)}<strong>${esc(a.provider_name || a.model)}</strong><span>(${esc(formatAttemptOutcome(a))}${lat})</span></span>`;
        }).join('<span class="trace-arrow">→</span>');
        traceRow = `
          <tr class="log-trace-row">
            <td colspan="7">
              <div class="trace-chain">
                <span class="muted small">路由轨迹:</span>
                ${steps}
              </div>
            </td>
          </tr>
        `;
      }

      return `
        <tr class="${hasTrace ? 'log-row-expandable' : ''}" data-log-id="${esc(l.id || '')}">
          <td class="tabular-nums muted">${fmtTime(l.timestamp)}</td>
          <td><span class="badge ${classifyClientBucket(l.client) === 'agents' ? 'badge-gold' : classifyClientBucket(l.client) === 'apps' ? 'badge-blue' : 'badge-neutral'}">${esc(l.client)}</span></td>
          <td>
            <span class="badge badge-neutral">${esc(l.requested_model || 'tier-auto')}</span>${downgradeTag}
            → <strong>${esc(l.provider_name || '-')}</strong>
            <span class="muted small">(${esc(l.upstream_model || '-')})</span>${traceHint}
          </td>
          <td class="tabular-nums">${l.latency_ms ? `${l.latency_ms}ms` : '-'}</td>
          <td class="tabular-nums">${fmtNum(l.total_tokens)}</td>
          <td class="tabular-nums" style="color:var(--gold-600);font-weight:800">${savedCNY > 0 ? `+¥${savedCNY.toFixed(3)}` : '-'}</td>
          <td>${statusBadge}</td>
        </tr>
        ${traceRow}
      `;
    }).join('');

    tbody.querySelectorAll('tr[data-log-id].log-row-expandable').forEach((tr) => {
      tr.addEventListener('click', () => {
        const id = tr.getAttribute('data-log-id');
        if (!id) return;
        soundFX.click();
        if (state.expandedLogIds.has(id)) state.expandedLogIds.delete(id);
        else state.expandedLogIds.add(id);
        renderRecentLogs(logs, fxRate);
      });
    });
  }

  // =========================================================================
  // 13. Render Free-Token Intel Board & Radar
  // =========================================================================
  function renderPromos() {
    const grid = $('promoIntelGrid');
    if (!grid) return;
    const all = state.promos || [];
    const activeCount = all.filter((p) => !p.expired).length;
    const badge = $('promoCountBadge');
    if (badge) {
      badge.textContent = `${activeCount}/${all.length} 条有效`;
    }
    const items = state.hideExpiredPromos ? all.filter((p) => !p.expired) : all;
    if (items.length === 0) {
      grid.innerHTML = '<div class="empty-state">当前没有可展示的免费 Token 情报，取消「隐藏已过期」或点击「刷新情报」。</div>';
      return;
    }

    const catIcon = { headline: 'star', weekend: 'bolt', trial: 'globe', app_free: 'goomba' };
    const catCls = { headline: 'badge-gold', weekend: 'badge-green', trial: 'badge-blue', app_free: 'badge-orange' };

    grid.innerHTML = items.map((p) => {
      const ico = catIcon[p.category] || 'sparkle';
      const cCls = catCls[p.category] || 'badge-neutral';
      let timePill = '';
      if (p.expired) {
        timePill = '<span class="badge badge-red">已过期</span>';
      } else if (p.expires_at && p.remaining_sec > 0) {
        timePill = `<span class="badge ${p.expiring_soon ? 'badge-orange' : 'badge-blue'} inline-ico-text">${pxIcon('clock', 11)}<span>剩 ${fmtDurationShort(p.remaining_sec)}</span></span>`;
      } else if (p.source_note) {
        timePill = `<span class="badge badge-neutral">${esc(p.source_note)}</span>`;
      }

      const cautionHTML = p.caution
        ? `<div class="promo-caution">${pxIcon('gate', 13)}<span>${esc(p.caution)}</span></div>`
        : '';

      const links = [];
      if (p.pricing_url) {
        links.push(`<a href="${esc(p.pricing_url)}" target="_blank" rel="noopener" class="btn btn-ghost btn-sm" data-watch-clipboard="${esc(p.vendor)}">价格页领免费版 ↗</a>`);
      } else if (p.signup_url) {
        links.push(`<a href="${esc(p.signup_url)}" target="_blank" rel="noopener" class="btn btn-ghost btn-sm" data-watch-clipboard="${esc(p.vendor)}">直达官方入口 ↗</a>`);
      }
      if (p.api_base_url && !p.expired) {
        const btnTxt = p.expiry_boost ? '限时冲刺接入' : (p.budget_guard ? '带防扣费锁接入' : '一键预填接入');
        links.push(`<button class="btn btn-gold btn-sm sweep-shine" type="button" data-promo-onboard="${esc(p.id)}">${pxIcon('bolt', 13)}<span>${btnTxt}</span></button>`);
      }

      const delBtn = p.is_custom
        ? `<button class="btn btn-ghost btn-sm" type="button" data-promo-del="${esc(p.id)}" title="移除这条自定义情报">${pxIcon('cross', 11)}<span>移除</span></button>`
        : '';
      const customTag = p.is_custom ? '<span class="badge badge-blue">自解析</span>' : '';

      return `
        <div class="promo-item ${p.expired ? 'is-expired' : ''} ${p.is_custom ? 'is-custom' : ''}">
          <div class="promo-top">
            <div class="promo-title-wrap">
              <span class="badge ${cCls} inline-ico-text">${pxIcon(ico, 12)}<span>${esc(p.category_label || p.category)}</span></span>
              <span class="badge badge-gold">${esc(p.quota_badge)}</span>
              ${customTag}
              ${timePill}
            </div>
            <span class="muted small">难度 ${esc(p.difficulty || '容易')}</span>
          </div>
          <div class="promo-title">${esc(p.title)}</div>
          <p class="promo-summary">${esc(p.summary)}</p>
          <div class="promo-steps"><strong>领取与接入路线：</strong>${esc(p.claim_steps)}</div>
          ${cautionHTML}
          <div class="promo-actions">${delBtn}${links.join('')}</div>
        </div>
      `;
    }).join('');

    grid.querySelectorAll('[data-watch-clipboard]').forEach((a) => {
      a.addEventListener('click', () => {
        state.watchingClipboardUntil = Date.now() + 5 * 60 * 1000;
      });
    });

    grid.querySelectorAll('[data-promo-del]').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const id = btn.getAttribute('data-promo-del');
        if (!id) return;
        try {
          const res = await api(`/api/radar/promos/${encodeURIComponent(id)}`, { method: 'DELETE' });
          state.promos = res.promos || [];
          renderPromos();
          soundFX.bump();
          toast('已移除自定义情报卡片', 'gold', 'brick');
        } catch (e) {
          toast(`移除失败：${e.message}`, 'err', 'cross');
        }
      });
    });

    grid.querySelectorAll('[data-promo-onboard]').forEach((btn) => {
      btn.addEventListener('click', () => {
        soundFX.click();
        const id = btn.getAttribute('data-promo-onboard');
        const p = all.find((x) => x.id === id);
        if (!p) return;
        openPromoOnboardModal(p);
      });
    });
  }

  function openPromoOnboardModal(p) {
    const isCN = !p.api_base_url || /\.(cn|antdigital\.com)/i.test(p.api_base_url) || ['ant-maas', 'bigmodel', 'siliconflow', 'modelscope'].includes((p.vendor || '').toLowerCase());
    openProviderModal({
      name: p.title,
      vendor: p.vendor || 'custom',
      format: 'openai',
      base_url: p.api_base_url || '',
      model: p.default_model || '',
      tier: p.default_tier || 't2',
      use_proxy: !isCN,
      rpm_limit: 30,
      rpd_limit: 500,
      total_token_limit: p.total_token_limit || (p.budget_guard ? 20000000 : 0),
      budget_guard: !!p.budget_guard,
      expiry_boost: !!p.expiry_boost || !!p.expires_at,
      expires_at: p.expires_at || '',
      billing_warning: p.caution || '',
      reset_tz: isCN ? 'Asia/Shanghai' : 'UTC',
      max_concurrency: 2,
      dial_timeout_ms: 5000,
      context_window_k: 128,
      tool_capable: true,
      priority: p.expiry_boost ? 88 : 75,
      enabled: true,
    });
  }

  async function runPromoTextParse(saveToBoard) {
    const rawText = ($('promoParserInput')?.value || '').trim();
    if (!rawText) {
      soundFX.bump();
      toast('请先粘贴一段免费 Token 情报文案或链接', 'gold', 'sparkle');
      return;
    }
    const useLLM = $('chkPromoParseUseLLM') ? $('chkPromoParseUseLLM').checked : true;
    const btn = saveToBoard ? $('btnPromoParseSave') : $('btnPromoParsePreview');
    const origHTML = btn ? btn.innerHTML : '';
    if (btn) {
      btn.disabled = true;
      btn.innerHTML = `${pxIcon('clock', 13)}<span>${useLLM ? 'AI 解析中…' : '正则解析中…'}</span>`;
    }
    soundFX.pipe();
    try {
      const res = await api('/api/radar/promos/parse', {
        method: 'POST',
        body: JSON.stringify({ raw_text: rawText, save: !!saveToBoard, use_llm: useLLM }),
      });
      const parsed = res.parsed || [];
      const box = $('promoParserResultBox');
      const statusEl = $('promoParserStatus');
      const listEl = $('promoParserPreviewList');

      if (box) box.classList.remove('hidden');
      const engineBadge = res.method === 'llm'
        ? `<span class="badge badge-green inline-ico-text">${pxIcon('sparkle', 12)}<span>AI 池内免费模型解析：${esc(res.model_used || 'auto')}</span></span>`
        : `<span class="badge badge-blue inline-ico-text">${pxIcon('radar', 12)}<span>本地正则引擎解析${res.fallback_reason ? '（' + esc(res.fallback_reason) + '）' : ''}</span></span>`;

      if (statusEl) {
        statusEl.innerHTML = `${engineBadge} <span class="muted small">共拆解出 <strong>${parsed.length}</strong> 条结构化情报${res.saved > 0 ? ' · 已永久存入情报板' : ''}</span>`;
      }

      if (listEl) {
        if (parsed.length === 0) {
          listEl.innerHTML = '<div class="empty-state">未能拆解出有效条目，请补充平台名、额度或链接后重试。</div>';
        } else {
          listEl.innerHTML = parsed.map((p, idx) => {
            const tags = [
              `<span class="badge badge-gold">${esc(p.quota_badge || '免费额度')}</span>`,
              p.budget_guard ? `<span class="badge badge-gold inline-ico-text">${pxIcon('gate', 11)}<span>防扣费锁</span></span>` : '',
              p.expires_at ? `<span class="badge badge-orange inline-ico-text">${pxIcon('clock', 11)}<span>${p.expired ? '已过期' : '剩 ' + fmtDurationShort(p.remaining_sec)}</span></span>` : '',
            ].filter(Boolean).join(' ');
            const warn = p.caution ? `<div class="promo-caution">${pxIcon('gate', 12)}<span>${esc(p.caution)}</span></div>` : '';
            const onboardBtn = p.api_base_url
              ? `<button class="btn btn-gold btn-sm" type="button" data-parsed-onboard="${idx}">${pxIcon('bolt', 12)}<span>带预设锁一键入池</span></button>`
              : `<button class="btn btn-ghost btn-sm" type="button" data-parsed-onboard="${idx}">${pxIcon('wrench', 12)}<span>手动补接口入池</span></button>`;
            return `
              <div class="promo-item is-custom">
                <div class="promo-top"><div class="promo-title-wrap">${tags}</div><span class="muted small">${esc(p.vendor || 'custom')}</span></div>
                <div class="promo-title">${esc(p.title)}</div>
                <p class="promo-summary">${esc(p.summary)}</p>
                ${p.api_base_url ? `<div class="muted small" style="font-family:var(--mono)">API: ${esc(p.api_base_url)}${p.default_model ? ' · ' + esc(p.default_model) : ''}</div>` : ''}
                ${warn}
                <div class="promo-actions">${onboardBtn}</div>
              </div>
            `;
          }).join('');

          listEl.querySelectorAll('[data-parsed-onboard]').forEach((ob) => {
            ob.addEventListener('click', () => {
              const idx = Number(ob.getAttribute('data-parsed-onboard'));
              if (parsed[idx]) openPromoOnboardModal(parsed[idx]);
            });
          });
        }
      }

      if (saveToBoard && res.promos) {
        state.promos = res.promos;
        renderPromos();
        soundFX.stageClear();
        fxEngine.spawnBurst(window.innerWidth * 0.5, 220, 24, 'coins');
        toast(`拆解完成！已存入 ${res.saved} 条情报到羊毛雷达（点击卡片即可带防扣费锁入池）`, 'ok', 'star');
      } else {
        soundFX.coin();
        toast(`解析预览完成：提取到 ${parsed.length} 条情报`, 'ok', 'sparkle');
      }
    } catch (e) {
      soundFX.bump();
      toast(`解析失败：${e.message}`, 'err', 'cross');
    } finally {
      if (btn) {
        btn.disabled = false;
        btn.innerHTML = origHTML;
      }
    }
  }

  async function refreshPromos() {
    const btn = $('btnRefreshPromos');
    const origHTML = btn ? btn.innerHTML : '';
    if (btn) {
      btn.disabled = true;
      btn.innerHTML = `${pxIcon('clock', 13)}<span>刷新中…</span>`;
    }
    try {
      const res = await api('/api/radar/promos');
      state.promos = res.promos || [];
      renderPromos();
      if (res.feed_error) {
        toast(`远程情报源拉取异常（已回退内置精选）：${res.feed_error}`, 'gold', 'radar');
      } else {
        soundFX.coin();
        toast(`免费 Token 情报板已刷新（共 ${state.promos.length} 条）`, 'ok', 'star');
      }
    } catch (e) {
      soundFX.bump();
      toast(`刷新情报失败：${e.message}`, 'err', 'cross');
    } finally {
      if (btn) {
        btn.disabled = false;
        btn.innerHTML = origHTML;
      }
    }
  }

  function renderRadar() {
    const models = state.radarCache.models || [];
    const q = ($('orSearchInput').value || '').trim().toLowerCase();
    const toolOnly = $('orToolOnlyCheck').checked;

    $('orCountBadge').textContent = `${models.length} 个免费`;
    if (state.radarCache.updated_at) {
      $('orMetaText').textContent = `最近扫描：${new Date(state.radarCache.updated_at).toLocaleString('zh-CN')} · ${state.radarCache.error ? '上次刷新报错：' + state.radarCache.error : '均已校验 prompt/completion 价格为 0'}`;
    } else if (state.radarCache.error) {
      $('orMetaText').textContent = `上次刷新失败：${state.radarCache.error}`;
    }

    const filtered = models.filter((m) => {
      if (toolOnly && !m.tool_capable) return false;
      if (q && !m.id.toLowerCase().includes(q) && !(m.name || '').toLowerCase().includes(q)) return false;
      return true;
    });

    const listEl = $('orModelsList');
    if (models.length === 0) {
      listEl.innerHTML = '<div class="empty-state">尚未刷新 OpenRouter `:free` 免费列表，点击上方「刷新免费雷达」立即探测。</div>';
    } else if (filtered.length === 0) {
      listEl.innerHTML = '<div class="empty-state">没有匹配的免费模型，请放宽筛选条件。</div>';
    } else {
      listEl.innerHTML = filtered.slice(0, 60).map((m) => {
        const ctxK = m.context_length ? `${Math.round(m.context_length / 1000)}K 上下文` : '未知上下文';
        const btn = m.in_pool
          ? `<span class="badge badge-green inline-ico-text">${pxIcon('check', 12)}<span>已在池中</span></span>`
          : `<button class="btn btn-gold btn-sm" data-add-or="${esc(m.id)}">+ 加入池</button>`;
        return `
          <div class="or-card">
            <div class="or-card-top">
              <div>
                <div class="or-name">${esc(m.name || m.id)}</div>
                <div class="or-id">${esc(m.id)}</div>
              </div>
              ${btn}
            </div>
            <div class="or-tags">
              <span class="badge ${m.tool_capable ? 'badge-green' : 'badge-neutral'}">${m.tool_capable ? '支持 Tools' : '纯文本'}</span>
              <span class="badge badge-gold">${ctxK}</span>
              <span class="badge badge-neutral">建议 ${esc((m.suggested_tier || 't3').toUpperCase())}</span>
            </div>
          </div>
        `;
      }).join('');

      listEl.querySelectorAll('[data-add-or]').forEach((btn) => {
        btn.addEventListener('click', () => {
          soundFX.click();
          const id = btn.getAttribute('data-add-or');
          const m = models.find((x) => x.id === id);
          if (!m) return;
          openProviderModal({
            name: `OpenRouter · ${m.name || m.id}`,
            vendor: 'openrouter',
            format: 'openai',
            base_url: 'https://openrouter.ai/api/v1',
            model: m.id,
            tier: m.suggested_tier || 't2',
            use_proxy: true,
            rpm_limit: 20,
            rpd_limit: 50,
            reset_tz: 'UTC',
            max_concurrency: 2,
            dial_timeout_ms: 8000,
            context_window_k: Math.max(16, Math.round((m.context_length || 64000) / 1000)),
            tool_capable: m.tool_capable,
            priority: 75,
            enabled: true,
          });
        });
      });
    }

    // Curated templates
    const allPill = $('tplRegionAllBtn');
    if (allPill) allPill.textContent = `全部 (${state.templates.length})`;
    const tpls = state.templates.filter((t) => state.regionFilter === 'all' || t.region === state.regionFilter);
    $('templatesGrid').innerHTML = tpls.map((t) => {
      const regionTag = t.region === 'cn'
        ? '<span class="badge badge-green">国内直连</span>'
        : t.region === 'local'
          ? '<span class="badge badge-blue">本地局域网</span>'
          : '<span class="badge badge-gold">海外 · 建议代理</span>';
      const ping = state.templatePings[t.key];
      let pingPill = '';
      if (ping) {
        if (ping.reachable) {
          const viaTxt = ping.via_proxy ? '代理' : '直连';
          const cls = ping.via_proxy ? 'tpl-ping-proxy' : 'tpl-ping-ok';
          pingPill = `<span class="tpl-ping-pill ${cls} tabular-nums" title="HTTP ${ping.status_code}">${ping.latency_ms}ms ${viaTxt}</span>`;
        } else {
          pingPill = `<span class="tpl-ping-pill tpl-ping-fail" title="${esc(ping.error || '超时或不可达')}">不可达</span>`;
        }
      }
      const guardTag = t.budget_guard
        ? `<span class="badge badge-gold inline-ico-text" title="${esc(t.billing_warning || '内置一次性总预算防扣费锁')}">${pxIcon('gate', 11)}<span>防扣费锁</span></span>`
        : '';
      const warnStrip = t.billing_warning
        ? `<div class="tpl-warn-strip">${pxIcon('gate', 12)}<span>${esc(t.billing_warning)}</span></div>`
        : '';
      const signupBtn = t.signup_url
        ? `<a href="${esc(t.signup_url)}" target="_blank" rel="noopener" class="btn btn-ghost btn-sm" data-watch-clipboard="${esc(t.key)}">直达领 Key ↗</a>`
        : '<span class="muted small">免 API Key 直连</span>';
      return `
        <div class="tpl-card">
          <div>
            <div class="tpl-head">
              <div class="tpl-title">${esc(t.name)}</div>
              <span class="badge badge-gold">${esc(t.badge)}</span>
            </div>
            <p class="tpl-summary">${esc(t.summary)}</p>
            ${warnStrip}
          </div>
          <div class="tpl-quota">
            <div>${regionTag} <span class="badge badge-neutral">推荐 ${esc(t.default_tier.toUpperCase())}</span> ${guardTag}${pingPill}</div>
            <div style="margin-top:6px">${esc(t.quota_hint)}</div>
          </div>
          <div class="tpl-actions">
            ${signupBtn}
            <button class="btn btn-gold btn-sm" data-tpl="${esc(t.key)}">填入 Key 入池</button>
          </div>
        </div>
      `;
    }).join('');

    $('templatesGrid').querySelectorAll('[data-watch-clipboard]').forEach((a) => {
      a.addEventListener('click', () => {
        state.watchingClipboardUntil = Date.now() + 5 * 60 * 1000;
      });
    });

    $('templatesGrid').querySelectorAll('[data-tpl]').forEach((btn) => {
      btn.addEventListener('click', () => {
        soundFX.click();
        const key = btn.getAttribute('data-tpl');
        const t = state.templates.find((x) => x.key === key);
        if (!t) return;
        openProviderModal({
          name: t.name,
          vendor: t.vendor,
          format: t.format,
          base_url: t.base_url,
          model: t.default_model,
          tier: t.default_tier,
          use_proxy: t.use_proxy,
          rpm_limit: t.rpm_limit,
          rpd_limit: t.rpd_limit,
          tpd_limit: t.tpd_limit,
          total_token_limit: t.total_token_limit || 0,
          budget_guard: !!t.budget_guard,
          billing_warning: t.billing_warning || '',
          reset_tz: t.reset_tz,
          max_concurrency: t.max_concurrency,
          dial_timeout_ms: t.dial_timeout_ms,
          context_window_k: t.context_window_k,
          tool_capable: t.tool_capable,
          priority: 70,
          enabled: true,
        });
      });
    });
  }

  // =========================================================================
  // 14. Render Pool Management & 3-Stage Boss Check Probe Animation
  // =========================================================================
  function renderPool() {
    const groups = [
      { key: 't1', icon: 'star', title: 'Tier T1 · 无敌星池（强推理 / 规划）', hint: '高智商模型，适合复杂分析与架构推理' },
      { key: 't2', icon: 'mushroom', title: 'Tier T2 · 超级蘑菇池（工具调用主力）', hint: 'AI Agents / IDE 带 tools 的核心执行池' },
      { key: 't3', icon: 'coin', title: 'Tier T3 · 金币体力池（零成本 / 极速 / 本地）', hint: '高频任务、文本摘要与本地 Ollama / llama.cpp' },
    ];

    const container = $('poolGroups');
    container.innerHTML = groups.map((g) => {
      const items = state.providers.filter((p) => p.tier === g.key);
      const body = items.length === 0
        ? '<div class="card empty-state">该档位暂无节点，可从「免费额度雷达」一键导入或点击右上角「+ 新增模型节点」。</div>'
        : `<div class="pool-list">${items.map(renderProviderCard).join('')}</div>`;
      return `
        <div class="pool-group" id="pool-group-${g.key}">
          <div class="pool-group-head">
            <div>
              <strong>${pxIcon(g.icon, 16)}<span>${esc(g.title)}</span></strong>
              <span class="muted small" style="margin-left:8px">${esc(g.hint)}</span>
            </div>
            <span class="badge badge-gold">${items.length} 个节点</span>
          </div>
          ${body}
        </div>
      `;
    }).join('');

    container.querySelectorAll('[data-probe]').forEach((btn) => {
      btn.addEventListener('click', () => runProviderProbe(btn.getAttribute('data-probe'), btn));
    });
    container.querySelectorAll('[data-clone]').forEach((btn) => {
      btn.addEventListener('click', () => {
        soundFX.click();
        const p = state.providers.find((x) => x.id === btn.getAttribute('data-clone'));
        if (p) openCloneKeyModal(p);
      });
    });
    container.querySelectorAll('[data-reset]').forEach((btn) => {
      btn.addEventListener('click', () => resetProvider(btn.getAttribute('data-reset')));
    });
    container.querySelectorAll('[data-toggle]').forEach((btn) => {
      btn.addEventListener('click', () => toggleProvider(btn.getAttribute('data-toggle')));
    });
    container.querySelectorAll('[data-edit]').forEach((btn) => {
      btn.addEventListener('click', () => {
        soundFX.click();
        const p = state.providers.find((x) => x.id === btn.getAttribute('data-edit'));
        if (p) openProviderModal(p, true);
      });
    });
    container.querySelectorAll('[data-del]').forEach((btn) => {
      btn.addEventListener('click', () => deleteProvider(btn.getAttribute('data-del')));
    });
  }

  function renderBossTrackerHTML(p) {
    const pr = p.last_probe;
    const isRunning = state.probingIds.has(p.id);

    if (isRunning) {
      return `
        <div class="boss-probe-track" data-boss-track="${esc(p.id)}">
          <span class="boss-stage running" data-stage="1">${pxIcon('clock', 12)} 1 连通破关…</span>
          <span class="boss-arrow">→</span>
          <span class="boss-stage running" data-stage="2">${pxIcon('clock', 12)} 2 工具召唤…</span>
          <span class="boss-arrow">→</span>
          <span class="boss-stage running" data-stage="3">${pxIcon('clock', 12)} 3 风控免疫…</span>
          <span class="boss-arrow">→</span>
          <span class="boss-stage running" data-stage="4">${pxIcon('clock', 12)} 4 防降智…</span>
        </div>
      `;
    }

    if (!pr) {
      return `
        <div class="boss-probe-track" data-boss-track="${esc(p.id)}">
          <span class="boss-stage" data-stage="1">${pxIcon('clock', 12)} 1 连通破关</span>
          <span class="boss-arrow">→</span>
          <span class="boss-stage" data-stage="2">${pxIcon('clock', 12)} 2 工具召唤</span>
          <span class="boss-arrow">→</span>
          <span class="boss-stage" data-stage="3">${pxIcon('clock', 12)} 3 风控免疫</span>
          <span class="boss-arrow">→</span>
          <span class="boss-stage" data-stage="4">${pxIcon('clock', 12)} 4 防降智</span>
        </div>
      `;
    }

    const s1 = pr.connectivity?.passed;
    const s2 = pr.tool_calling?.passed;
    const s3 = pr.security_tone?.passed;
    const hasS4 = !!pr.quality_check;
    const s4 = hasS4 ? !!pr.quality_check.passed : null;
    const allClear = s1 && s2 && s3 && (s4 !== false);
    const latText = pr.connectivity?.latency_ms ? ` ${pr.connectivity.latency_ms}ms` : '';
    const s4Cls = !hasS4 ? '' : (s4 ? 'pass' : 'warn');
    const s4Icon = !hasS4 ? 'clock' : (s4 ? 'check' : 'cross');
    const s4Text = !hasS4 ? '4 防降智' : (s4 ? '4 防降智' : '4 疑似降智');

    return `
      <div class="boss-probe-track" data-boss-track="${esc(p.id)}">
        <span class="boss-stage ${s1 ? 'pass' : 'fail'}" data-stage="1" title="${esc(pr.connectivity?.detail || '')}">
          ${pxIcon(s1 ? 'check' : 'cross', 12)} 1 连通破关${latText}
        </span>
        <span class="boss-arrow">→</span>
        <span class="boss-stage ${s2 ? 'pass' : 'warn'}" data-stage="2" title="${esc(pr.tool_calling?.detail || '')}">
          ${pxIcon(s2 ? 'check' : 'cross', 12)} 2 工具召唤
        </span>
        <span class="boss-arrow">→</span>
        <span class="boss-stage ${s3 ? 'pass' : 'fail'}" data-stage="3" title="${esc(pr.security_tone?.detail || '')}">
          ${pxIcon(s3 ? 'check' : 'cross', 12)} 3 风控免疫
        </span>
        <span class="boss-arrow">→</span>
        <span class="boss-stage ${s4Cls}" data-stage="4" title="${esc(pr.quality_check?.detail || '点击 4 步体检验证是否被量化降智')}">
          ${pxIcon(s4Icon, 12)} ${s4Text}
        </span>
        ${allClear ? `<span class="stage-clear-badge inline-ico-text">${pxIcon('flag', 13)}<span>STAGE CLEAR!</span></span>` : ''}
      </div>
    `;
  }

  function renderProviderCard(p) {
    const rt = p.runtime || {};
    const status = rt.health_status || 'healthy';
    const lampCls = `lamp-${status}`;
    const statusLabel = {
      healthy: '健康',
      busy: '忙碌中',
      cooldown: '冷却熔断',
      exhausted: '日额耗尽',
      budget_capped: '总预算锁死',
      expired: '活动已过期',
      disabled: '已停用',
    }[status] || status;

    const qc = p.last_probe?.quality_check;
    const allClear = !!(p.last_probe?.connectivity?.passed && p.last_probe?.tool_calling?.passed && p.last_probe?.security_tone?.passed && (!qc || qc.passed));
    const rpdPct = p.rpd_limit > 0 ? Math.min(100, Math.round((p.daily_requests / p.rpd_limit) * 100)) : 0;
    const cooldownBanner = status === 'expired'
      ? `<div class="cooldown-banner">已自动下线：活动到期时间已过，防止过期后误扣费</div>`
      : (p.cooldown_reason
        ? `<div class="cooldown-banner">熔断/锁死提示：${esc(p.cooldown_reason)}</div>`
        : (p.last_error ? `<div class="cooldown-banner">最近错误：${esc(p.last_error)}</div>` : ''));

    let expiryBadge = '';
    if (status === 'expired') {
      expiryBadge = '<span class="badge badge-red">已过期锁死</span>';
    } else if (p.expires_at && rt.expires_in_sec > 0) {
      expiryBadge = `<span class="badge ${rt.expiring_soon ? 'badge-orange' : 'badge-blue'} inline-ico-text">${pxIcon('clock', 11)}<span>剩 ${fmtDurationShort(rt.expires_in_sec)}${p.expiry_boost && rt.expiring_soon ? ' · 冲刺中' : ''}</span></span>`;
    }
    const guardBadge = p.budget_guard
      ? `<span class="badge ${status === 'budget_capped' ? 'badge-red' : 'badge-gold'} inline-ico-text">${pxIcon('gate', 11)}<span>${status === 'budget_capped' ? '预算已锁死' : '防扣费锁'}</span></span>`
      : '';
    const iqWarnBadge = (qc && !qc.passed)
      ? `<span class="badge badge-orange" title="${esc(qc.detail || '')}">疑似降智</span>`
      : '';

    let budgetHTML = '';
    if (p.total_token_limit > 0 || p.total_req_limit > 0) {
      const pct = rt.budget_used_pct || 0;
      const lbl = p.total_token_limit > 0
        ? `总预算 ${fmtNum(p.total_tokens || 0)}/${fmtNum(p.total_token_limit)} tok`
        : `总请求 ${fmtNum(p.total_requests || 0)}/${fmtNum(p.total_req_limit)}`;
      budgetHTML = `
        <div class="budget-mini-wrap">
          <div class="progress-track">
            <div class="progress-fill ${pct >= 85 ? 'warn' : 'gold'}" style="width:${Math.min(100, pct)}%"></div>
          </div>
          <div style="display:flex;justify-content:space-between" class="muted small">
            <span>${lbl}</span>
            <span>${pct >= 100 ? '已锁死' : `${pct}% · 永不重置`}</span>
          </div>
        </div>
      `;
    }

    return `
      <div class="provider-card ${p.enabled ? '' : 'disabled'} ${allClear ? 'stage-clear-glow' : ''}" data-provider-card="${esc(p.id)}">
        <div class="prov-main">
          <div class="prov-title-row">
            <span class="status-lamp ${lampCls}" title="${statusLabel}"></span>
            <span class="prov-name">${esc(p.name)}</span>
            <span class="badge ${p.is_paid ? 'badge-orange' : 'badge-green'}">${p.is_paid ? '付费保底' : '零成本'}</span>
            <span class="badge badge-neutral">${esc(p.format)}</span>
            <span class="badge ${p.tool_capable ? 'badge-blue' : 'badge-neutral'}">${p.tool_capable ? 'Tools OK' : '无 Tools'}</span>
            ${guardBadge}
            ${expiryBadge}
            ${iqWarnBadge}
            ${p.max_concurrency > 0 ? `<span class="badge badge-neutral">并发≤${p.max_concurrency}</span>` : ''}
            ${p.use_proxy ? '<span class="badge badge-gold">代理</span>' : '<span class="badge badge-neutral">直连</span>'}
          </div>
          <div class="prov-meta">${esc(p.model)} · ${esc(p.base_url)} · Key: ${esc(p.api_key_preview || '免密')}</div>
          ${renderBossTrackerHTML(p)}
          ${cooldownBanner}
        </div>

        <div class="prov-quota tabular-nums">
          <div style="display:flex;justify-content:space-between">
            <span>RPM: ${rt.current_rpm || 0}/${p.rpm_limit || '∞'} · 并发: ${rt.active_concurrency || 0}/${p.max_concurrency || '∞'}</span>
            <span>权重 ${p.priority}</span>
          </div>
          <div class="progress-track">
            <div class="progress-fill ${rpdPct > 85 ? 'warn' : 'green'}" style="width:${p.rpd_limit > 0 ? rpdPct : 0}%"></div>
          </div>
          <div style="display:flex;justify-content:space-between" class="muted small">
            <span>日请求 ${p.daily_requests}/${p.rpd_limit || '∞'}</span>
            <span>${p.reset_tz === 'Asia/Shanghai' ? '北京时间' : 'UTC'} · ${fmtCountdown(rt.next_reset_in_sec)}</span>
          </div>
          ${budgetHTML}
        </div>

        <div class="prov-actions">
          <button class="btn btn-gold btn-sm" data-probe="${esc(p.id)}">${pxIcon('flag', 13)}<span>4步体检</span></button>
          <button class="btn btn-ghost btn-sm" data-clone="${esc(p.id)}" title="复用该节点 API Key 快速添加同厂其他模型">${pxIcon('clone', 13)}<span>克隆 Key</span></button>
          <button class="btn btn-ghost btn-sm" data-reset="${esc(p.id)}">重置熔断</button>
          <button class="btn btn-ghost btn-sm" data-toggle="${esc(p.id)}">${p.enabled ? '停用' : '启用'}</button>
          <button class="btn btn-ghost btn-sm" data-edit="${esc(p.id)}">编辑</button>
          <button class="btn btn-danger btn-sm" data-del="${esc(p.id)}">删除</button>
        </div>
      </div>
    `;
  }

  function sleep(ms) {
    return new Promise((r) => setTimeout(r, ms));
  }

  async function runProviderProbe(id, btn) {
    const origHTML = btn.innerHTML;
    btn.disabled = true;
    btn.innerHTML = `${pxIcon('clock', 13)}<span>闯关中…</span>`;
    state.probingIds.add(id);
    soundFX.click();

    // Immediately show pulsing 3-stage tracker on the card
    const trackEl = document.querySelector(`[data-boss-track="${CSS.escape(id)}"]`);
    if (trackEl) {
      trackEl.querySelectorAll('.boss-stage').forEach((s) => {
        s.className = 'boss-stage running';
      });
    }

    try {
      const res = await api(`/api/providers/${encodeURIComponent(id)}/probe`, { method: 'POST' });
      const pr = res.probe;
      const stages = [
        { idx: 1, passed: !!pr.connectivity?.passed, label: `1 连通破关 ${pr.connectivity?.latency_ms || 0}ms`, failCls: 'fail', detail: pr.connectivity?.detail || '' },
        { idx: 2, passed: !!pr.tool_calling?.passed, label: '2 工具召唤', failCls: 'warn', detail: pr.tool_calling?.detail || '' },
        { idx: 3, passed: !!pr.security_tone?.passed, label: '3 风控免疫', failCls: 'fail', detail: pr.security_tone?.detail || '' },
        { idx: 4, passed: !!pr.quality_check?.passed, label: pr.quality_check?.passed ? '4 防降智' : '4 疑似降智', failCls: 'warn', detail: pr.quality_check?.detail || '' },
      ];

      // Sequential 4-stage Mario flag/star reveal animation
      const liveTrack = document.querySelector(`[data-boss-track="${CSS.escape(id)}"]`);
      for (const st of stages) {
        if (liveTrack) {
          const el = liveTrack.querySelector(`[data-stage="${st.idx}"]`);
          if (el) {
            el.className = `boss-stage ${st.passed ? 'pass pop-star' : st.failCls}`;
            el.title = st.detail;
            el.innerHTML = `${pxIcon(st.passed ? 'check' : 'cross', 12)} ${esc(st.label)}`;
          }
        }
        if (st.passed) soundFX.coin();
        else soundFX.bump();
        await sleep(200);
      }

      const all4 = stages.every((s) => s.passed);
      if (all4) {
        soundFX.stageClear();
        bumpCombo(1);
        const rect = btn.getBoundingClientRect();
        fxEngine.spawnBurst(rect.left + rect.width / 2, rect.top, 32, 'clear');
        toast(`STAGE CLEAR! 四步体检全通关（含防降智校验 · 延迟 ${pr.connectivity.latency_ms}ms）`, 'ok', 'flag');
      } else if (pr.overall_ok) {
        const iqNote = pr.quality_check && !pr.quality_check.passed ? ' · 疑似量化降智' : '';
        toast(`体检通过！延迟 ${pr.connectivity.latency_ms}ms · Tool Call: ${pr.tool_calling.passed ? '支持' : '不支持'}${iqNote}`, 'ok', 'check');
      } else {
        toast(`体检完成但有异常：${pr.connectivity.passed ? pr.security_tone.detail : pr.connectivity.detail}`, 'err', 'cross');
      }

      state.probingIds.delete(id);
      await loadAll(true);
    } catch (e) {
      state.probingIds.delete(id);
      soundFX.bump();
      toast(`体检失败：${e.message}`, 'err', 'cross');
      renderPool();
    } finally {
      btn.disabled = false;
      btn.innerHTML = origHTML;
    }
  }

  async function resetProvider(id) {
    try {
      await api(`/api/providers/${encodeURIComponent(id)}/reset`, { method: 'POST', body: JSON.stringify({ reset_daily: false }) });
      soundFX.powerup();
      toast('已清除该节点的熔断与冷却状态，满血复活！', 'ok', 'mushroom');
      await loadAll(true);
    } catch (e) {
      soundFX.bump();
      toast(`重置失败：${e.message}`, 'err', 'cross');
    }
  }

  async function toggleProvider(id) {
    const p = state.providers.find((x) => x.id === id);
    if (!p) return;
    try {
      await api(`/api/providers/${encodeURIComponent(id)}`, {
        method: 'PUT',
        body: JSON.stringify({ enabled: !p.enabled }),
      });
      if (p.enabled) soundFX.pipe();
      else soundFX.coin();
      toast(p.enabled ? '已停用该节点' : '已重新启用该节点', 'gold', p.enabled ? 'pipe' : 'check');
      await loadAll(true);
    } catch (e) {
      soundFX.bump();
      toast(`操作失败：${e.message}`, 'err', 'cross');
    }
  }

  async function deleteProvider(id) {
    const p = state.providers.find((x) => x.id === id);
    if (!p) return;
    if (!window.confirm(`确定从模型池移除「${p.name}」吗？`)) return;
    try {
      await api(`/api/providers/${encodeURIComponent(id)}`, { method: 'DELETE' });
      soundFX.bump();
      toast('节点已移除', 'gold', 'brick');
      await loadAll(true);
    } catch (e) {
      soundFX.bump();
      toast(`删除失败：${e.message}`, 'err', 'cross');
    }
  }

  // =========================================================================
  // 15. Provider Modal, Radar Refresh, Sync & Settings
  // =========================================================================
  function openProviderModal(initial = {}, isEdit = false, cloneFrom = null) {
    soundFX.pipe();
    state.discoveredModels = [];
    state.selectedDiscoveredModels.clear();
    $('pfDiscoverBox').classList.add('hidden');
    $('pfDiscoverList').innerHTML = '';
    $('pfDiscoverSearch').value = '';

    const isClone = !!cloneFrom;
    $('providerModalTitle').innerHTML = isEdit
      ? `${pxIcon('wrench', 16)}<span>编辑模型节点</span>`
      : isClone
        ? `${pxIcon('clone', 16)}<span>一 Key 多模型克隆（服务端安全复用 Key）</span>`
        : `${pxIcon('mushroom', 16)}<span>添加模型节点入池</span>`;
    $('pfId').value = isEdit ? (initial.id || '') : '';
    $('pfCloneFromId').value = isClone ? cloneFrom.id : '';
    const cloneBanner = $('pfCloneBanner');
    if (cloneBanner) {
      cloneBanner.classList.toggle('hidden', !isClone);
      if (isClone) {
        $('pfCloneBannerText').textContent = `正在复用「${cloneFrom.name}」的 API Key (${cloneFrom.api_key_preview || '免密'}) · 可点击「拉取 /models」勾选多个模型一键批量入池！`;
      }
    }

    const warnBanner = $('pfBillingWarnBanner');
    if (warnBanner) {
      const warnMsg = initial.billing_warning || (initial.budget_guard ? '已开启一次性防扣费硬锁：累计用量达到封顶或上游提示欠费时立即锁死，防止归零倒扣费。' : '');
      warnBanner.classList.toggle('hidden', !warnMsg);
      if (warnMsg) $('pfBillingWarnText').textContent = warnMsg;
    }

    $('pfName').value = initial.name || '';
    $('pfVendor').value = initial.vendor || '';
    $('pfFormat').value = initial.format || 'openai';
    $('pfTier').value = initial.tier || 't2';
    $('pfBaseURL').value = initial.base_url || '';
    $('pfModel').value = initial.model || '';
    $('pfAPIKey').value = '';
    $('pfKeyHint').textContent = isClone
      ? `（自动继承 ${cloneFrom.api_key_preview || '源节点 Key'}，留空即可）`
      : isEdit && initial.has_api_key
        ? `（已配置 ${initial.api_key_preview}，留空保持不变）`
        : '（本地算力可留空）';
    $('pfRPM').value = initial.rpm_limit ?? 20;
    $('pfRPD').value = initial.rpd_limit ?? 200;
    $('pfTPD').value = initial.tpd_limit ?? 0;
    $('pfTotalTokenLimit').value = initial.total_token_limit ?? 0;
    $('pfTotalReqLimit').value = initial.total_req_limit ?? 0;
    $('pfExpiresAt').value = toDateTimeLocalValue(initial.expires_at);
    $('pfBudgetGuard').checked = !!initial.budget_guard;
    $('pfExpiryBoost').checked = initial.expiry_boost ?? !!initial.expires_at;
    $('pfConc').value = initial.max_concurrency ?? 2;
    $('pfPriority').value = initial.priority ?? 60;
    $('pfTZ').value = initial.reset_tz || 'UTC';
    $('pfCtx').value = initial.context_window_k ?? 128;
    $('pfDialMS').value = initial.dial_timeout_ms ?? 5000;
    $('pfProxyURL').value = initial.proxy_url || '';
    $('pfEnabled').checked = initial.enabled !== false;
    $('pfToolCapable').checked = initial.tool_capable !== false;
    $('pfUseProxy').checked = !!initial.use_proxy;
    $('pfIsPaid').checked = !!initial.is_paid;
    updateProviderSubmitLabel();

    $('providerModal').classList.remove('hidden');
  }

  function openCloneKeyModal(src) {
    openProviderModal({
      name: src.vendor || src.name,
      vendor: src.vendor,
      format: src.format,
      base_url: src.base_url,
      model: '',
      tier: src.tier,
      use_proxy: src.use_proxy,
      proxy_url: src.proxy_url,
      rpm_limit: src.rpm_limit,
      rpd_limit: src.rpd_limit,
      tpd_limit: src.tpd_limit,
      total_token_limit: src.total_token_limit,
      total_req_limit: src.total_req_limit,
      expires_at: src.expires_at,
      expiry_boost: src.expiry_boost,
      budget_guard: src.budget_guard,
      reset_tz: src.reset_tz,
      max_concurrency: src.max_concurrency,
      dial_timeout_ms: src.dial_timeout_ms,
      context_window_k: src.context_window_k,
      tool_capable: src.tool_capable,
      priority: src.priority,
      enabled: true,
      is_paid: src.is_paid,
    }, false, src);
  }

  function updateProviderSubmitLabel() {
    const btn = $('btnSubmitProvider');
    if (!btn) return;
    const n = state.selectedDiscoveredModels.size;
    const isEdit = !!$('pfId').value.trim();
    if (!isEdit && n > 1) {
      btn.textContent = `批量入池 (${n} 个模型)`;
    } else {
      btn.textContent = isEdit ? '保存修改' : '保存节点';
    }
  }

  function renderDiscoveredModelsList() {
    const q = ($('pfDiscoverSearch').value || '').trim().toLowerCase();
    const filtered = state.discoveredModels.filter((m) => !q || m.id.toLowerCase().includes(q) || (m.name || '').toLowerCase().includes(q));
    const listEl = $('pfDiscoverList');
    const isEdit = !!$('pfId').value.trim();
    $('pfDiscoverTitle').textContent = isEdit
      ? `已拉取 ${state.discoveredModels.length} 个上游模型（点击选中填入）`
      : `已拉取 ${state.discoveredModels.length} 个上游模型（已选 ${state.selectedDiscoveredModels.size} 个 · 勾选多个可 1 Key 批量入池）`;

    if (filtered.length === 0) {
      listEl.innerHTML = '<div class="muted small">无匹配模型</div>';
      return;
    }
    listEl.innerHTML = filtered.slice(0, 120).map((m) => {
      const checked = state.selectedDiscoveredModels.has(m.id);
      return `
        <label class="discover-item ${checked ? 'selected' : ''}" title="${esc(m.id)}">
          <input type="checkbox" data-disc-model="${esc(m.id)}" ${checked ? 'checked' : ''} />
          <span class="discover-item-id">${esc(m.id)}</span>
        </label>
      `;
    }).join('');

    listEl.querySelectorAll('input[data-disc-model]').forEach((cb) => {
      cb.addEventListener('change', () => {
        const mid = cb.getAttribute('data-disc-model');
        if (isEdit) {
          state.selectedDiscoveredModels.clear();
          if (cb.checked) state.selectedDiscoveredModels.add(mid);
          $('pfModel').value = mid;
        } else {
          if (cb.checked) {
            state.selectedDiscoveredModels.add(mid);
            if (!$('pfModel').value.trim()) $('pfModel').value = mid;
          } else {
            state.selectedDiscoveredModels.delete(mid);
          }
          if (state.selectedDiscoveredModels.size === 1) {
            $('pfModel').value = [...state.selectedDiscoveredModels][0];
          }
        }
        updateProviderSubmitLabel();
        renderDiscoveredModelsList();
      });
    });
  }

  async function discoverProviderModels() {
    const btn = $('btnDiscoverModels');
    const baseURL = $('pfBaseURL').value.trim();
    if (!baseURL) {
      soundFX.bump();
      toast('请先填写 Base URL', 'err', 'cross');
      return;
    }
    const origHTML = btn.innerHTML;
    btn.disabled = true;
    btn.innerHTML = `${pxIcon('clock', 13)}<span>拉取中…</span>`;
    soundFX.click();
    try {
      const providerId = $('pfCloneFromId').value.trim() || $('pfId').value.trim();
      const res = await api('/api/providers/discover-models', {
        method: 'POST',
        body: JSON.stringify({
          provider_id: providerId,
          base_url: baseURL,
          api_key: $('pfAPIKey').value.trim(),
          format: $('pfFormat').value,
          use_proxy: $('pfUseProxy').checked,
          proxy_url: $('pfProxyURL').value.trim(),
        }),
      });
      state.discoveredModels = res.models || [];
      $('pfDiscoverBox').classList.remove('hidden');
      renderDiscoveredModelsList();
      soundFX.coin();
      toast(`已从上游拉取 ${state.discoveredModels.length} 个模型！勾选多个即可 1 Key 批量入池`, 'ok', 'radar');
    } catch (err) {
      soundFX.bump();
      toast(`拉取 /models 失败：${err.message}`, 'err', 'cross');
    } finally {
      btn.disabled = false;
      btn.innerHTML = origHTML;
    }
  }

  async function submitProviderForm(e) {
    e.preventDefault();
    const id = $('pfId').value.trim();
    const cloneFromId = $('pfCloneFromId').value.trim();
    const payload = {
      name: $('pfName').value.trim(),
      vendor: $('pfVendor').value.trim() || 'custom',
      format: $('pfFormat').value,
      tier: $('pfTier').value,
      base_url: $('pfBaseURL').value.trim(),
      model: $('pfModel').value.trim(),
      rpm_limit: Number($('pfRPM').value) || 0,
      rpd_limit: Number($('pfRPD').value) || 0,
      tpd_limit: Number($('pfTPD').value) || 0,
      total_token_limit: Number($('pfTotalTokenLimit').value) || 0,
      total_req_limit: Number($('pfTotalReqLimit').value) || 0,
      budget_guard: $('pfBudgetGuard').checked,
      expiry_boost: $('pfExpiryBoost').checked,
      max_concurrency: Number($('pfConc').value) || 0,
      priority: Number($('pfPriority').value) || 50,
      reset_tz: $('pfTZ').value,
      context_window_k: Number($('pfCtx').value) || 128,
      dial_timeout_ms: Number($('pfDialMS').value) || 5000,
      proxy_url: $('pfProxyURL').value.trim(),
      enabled: $('pfEnabled').checked,
      tool_capable: $('pfToolCapable').checked,
      use_proxy: $('pfUseProxy').checked,
      is_paid: $('pfIsPaid').checked,
    };
    const expVal = ($('pfExpiresAt')?.value || '').trim();
    if (expVal) {
      const expDate = new Date(expVal);
      payload.expires_at = Number.isNaN(expDate.getTime()) ? expVal : expDate.toISOString();
    } else if (id) {
      payload.expires_at = null;
    }
    const keyVal = $('pfAPIKey').value.trim();
    if (keyVal !== '') {
      payload.api_key = keyVal;
    } else if (!id) {
      payload.api_key = '';
      if (cloneFromId) payload.clone_key_from_id = cloneFromId;
    }

    try {
      if (id) {
        await api(`/api/providers/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(payload) });
        soundFX.coin();
        toast('节点配置已更新', 'ok', 'check');
      } else if (state.selectedDiscoveredModels.size > 1) {
        const models = [...state.selectedDiscoveredModels];
        const res = await api('/api/providers/batch', {
          method: 'POST',
          body: JSON.stringify({
            base: payload,
            models,
            clone_key_from_id: cloneFromId,
          }),
        });
        soundFX.stageClear();
        fxEngine.spawnBurst(window.innerWidth * 0.5, 180, 28, 'coins');
        toast(`1 Key 批量入池完成：新增 ${res.created} 个模型${res.skipped ? `（跳过重复 ${res.skipped} 个）` : ''}`, 'ok', 'clone');
      } else {
        await api('/api/providers', { method: 'POST', body: JSON.stringify(payload) });
        soundFX.powerup();
        toast('新模型节点已入池！建议顺手点一下「4步体检」', 'ok', 'mushroom');
      }
      $('providerModal').classList.add('hidden');
      await loadAll(true);
    } catch (err) {
      soundFX.bump();
      toast(`保存失败：${err.message}`, 'err', 'cross');
    }
  }

  async function refreshRadarWithCoins() {
    soundFX.pipe();
    const finishSplash = showCoinSplash(
      ['正在热身省钱管道… 扫描 OpenRouter 全球免费通道', '筛查零元 :free 模型与工具调用支持…', '免费雷达更新完成 100%'],
      '实时探测中 · 请稍候'
    );
    const minWait = new Promise((r) => setTimeout(r, 1080));
    try {
      const [res] = await Promise.all([
        api('/api/radar/refresh', { method: 'POST' }),
        minWait,
      ]);
      finishSplash();
      soundFX.coin();
      unlockAchievement('global_radar', false);
      toast(`免费雷达已刷新：发现 ${res.count} 个 OpenRouter 零成本模型！`, 'ok', 'radar');
      await loadAll(true);
      switchTab('radar', false);
    } catch (e) {
      await minWait;
      finishSplash();
      soundFX.bump();
      toast(e.message, 'err', 'cross');
    }
  }

  async function submitSyncOpenRouter(e) {
    e.preventDefault();
    const apiKey = $('syncORKey').value.trim();
    const maxImport = Number($('syncMaxImport').value) || 8;
    try {
      const res = await api('/api/radar/openrouter/sync', {
        method: 'POST',
        body: JSON.stringify({ api_key: apiKey, max_import: maxImport, refresh: (state.radarCache.models || []).length === 0 }),
      });
      $('syncModal').classList.add('hidden');
      soundFX.powerup();
      fxEngine.spawnBurst(window.innerWidth * 0.5, 160, 28, 'coins');
      toast(`同步完成：新增 ${res.added} 个、更新 ${res.updated} 个、停用下架 ${res.disabled} 个`, 'ok', 'bolt');
      await loadAll(true);
      switchTab('pool', false);
    } catch (err) {
      soundFX.bump();
      toast(`同步失败：${err.message}`, 'err', 'cross');
    }
  }

  async function openSettingsModal() {
    soundFX.pipe();
    $('stProxy').value = state.settings.global_proxy_url || '';
    $('stORKey').value = '';
    $('stORKeyHint').textContent = state.settings.openrouter_key_set
      ? `已保存 Key：${state.settings.openrouter_key_preview}（留空保持不变）`
      : '尚未配置 OpenRouter API Key';
    $('stFX').value = state.settings.fx_rate_cny || 7.25;
    if ($('stPromoFeedURL')) $('stPromoFeedURL').value = state.settings.promo_feed_url || '';
    $('stStrictZero').checked = !!state.settings.strict_zero_cost;
    $('stAutoStart').checked = !!state.autoStartEnabled;
    $('settingsModal').classList.remove('hidden');
    try {
      const as = await api('/api/system/autostart');
      state.autoStartEnabled = !!as.enabled;
      $('stAutoStart').checked = state.autoStartEnabled;
    } catch (_) {}
  }

  async function submitSettingsForm(e) {
    e.preventDefault();
    const payload = {
      global_proxy_url: $('stProxy').value.trim(),
      fx_rate_cny: Number($('stFX').value) || 7.25,
      promo_feed_url: ($('stPromoFeedURL')?.value || '').trim(),
      strict_zero_cost: $('stStrictZero').checked,
    };
    const orKey = $('stORKey').value.trim();
    if (orKey !== '') payload.openrouter_api_key = orKey;
    const wantAutoStart = $('stAutoStart').checked;
    try {
      await api('/api/settings', { method: 'PUT', body: JSON.stringify(payload) });
      if (wantAutoStart !== state.autoStartEnabled) {
        const asRes = await api('/api/system/autostart', {
          method: 'POST',
          body: JSON.stringify({ enabled: wantAutoStart }),
        });
        state.autoStartEnabled = !!asRes.enabled;
      }
      $('settingsModal').classList.add('hidden');
      soundFX.coin();
      toast('全局设置已保存', 'ok', 'gear');
      await loadAll(true);
    } catch (err) {
      soundFX.bump();
      toast(`保存失败：${err.message}`, 'err', 'cross');
    }
  }

  // =========================================================================
  // 15B. Platform Upgrade Features: Proxy Detect, Ping, Batch Probe,
  //      Universal Local Scanner, Magic Paste, Clipboard Catcher, Backup & SSE
  // =========================================================================
  async function detectSystemProxy(applyAndSave = false) {
    soundFX.click();
    try {
      const res = await api('/api/system/proxy-detect');
      if (!res.proxy_url) {
        toast('未检测到系统代理（请检查代理软件是否开启系统代理）', 'gold', 'globe');
        return;
      }
      if ($('stProxy')) $('stProxy').value = res.proxy_url;
      if (applyAndSave) {
        await api('/api/settings', { method: 'PUT', body: JSON.stringify({ global_proxy_url: res.proxy_url }) });
        await loadAll(true);
        soundFX.coin();
        toast(`已自动识别并启用系统代理：${res.proxy_url} (${res.source})`, 'ok', 'globe');
      } else {
        soundFX.coin();
        toast(`已识别系统代理：${res.proxy_url}（点「保存设置」生效）`, 'ok', 'globe');
      }
    } catch (e) {
      soundFX.bump();
      toast(`识别系统代理失败：${e.message}`, 'err', 'cross');
    }
  }

  async function pingTemplates(quiet = false) {
    const btn = $('btnPingTemplates');
    const origHTML = btn ? btn.innerHTML : '';
    if (btn) {
      btn.disabled = true;
      btn.innerHTML = `${pxIcon('clock', 15)}<span>测速中…</span>`;
    }
    try {
      const res = await api('/api/radar/ping', { method: 'POST' });
      const list = res.results || [];
      let okCount = 0;
      list.forEach((item) => {
        state.templatePings[item.key] = item;
        if (item.reachable) okCount++;
      });
      renderRadar();
      if (!quiet) {
        soundFX.coin();
        toast(`全厂商测速完成：${okCount}/${list.length} 个通道可达`, 'ok', 'radar');
      }
    } catch (e) {
      if (!quiet) {
        soundFX.bump();
        toast(`测速失败：${e.message}`, 'err', 'cross');
      }
    } finally {
      if (btn) {
        btn.disabled = false;
        btn.innerHTML = origHTML;
      }
    }
  }

  async function runProbeAll() {
    const enabledCount = state.providers.filter((p) => p.enabled).length;
    if (enabledCount === 0) {
      soundFX.bump();
      toast('当前没有已启用的模型节点可体检', 'gold', 'flag');
      return;
    }
    const btn = $('btnProbeAll');
    const bar = $('probeAllProgress');
    const origHTML = btn.innerHTML;
    btn.disabled = true;
    btn.innerHTML = `${pxIcon('clock', 15)}<span>全池体检中…</span>`;
    bar.classList.remove('hidden');
    bar.innerHTML = `<span>${pxIcon('flag', 15)} 正在并发体检 ${enabledCount} 个已启用节点（并发度=3，含连通性 / Tool Calling / 安全术语）…</span><span class="badge badge-gold">运行中</span>`;
    soundFX.pipe();
    try {
      const res = await api('/api/providers/probe-all', { method: 'POST' });
      const allPass = res.total > 0 && res.failed === 0;
      bar.innerHTML = `<span>${pxIcon(allPass ? 'flag' : 'check', 15)} 全池体检完成：通过 ${res.passed}/${res.total} 个（支持 Tools: ${res.tool_capable_passed} 个）</span><button class="btn btn-ghost btn-sm" id="btnHideProbeBar" type="button">收起</button>`;
      $('btnHideProbeBar')?.addEventListener('click', () => bar.classList.add('hidden'));
      if (allPass) {
        soundFX.stageClear();
        fxEngine.spawnBurst(window.innerWidth * 0.5, 160, 36, 'clear');
        toast(`STAGE CLEAR! 全池 ${res.passed}/${res.total} 个节点全部体检通关！`, 'ok', 'flag');
      } else {
        soundFX.coin();
        toast(`全池体检完成：${res.passed} 通过 / ${res.failed} 异常`, res.passed > 0 ? 'gold' : 'err', 'flag');
      }
      await loadAll(true);
    } catch (e) {
      bar.classList.add('hidden');
      soundFX.bump();
      toast(`全池体检失败：${e.message}`, 'err', 'cross');
    } finally {
      btn.disabled = false;
      btn.innerHTML = origHTML;
    }
  }

  // --- Universal Local Machine Scanner ---
  async function openLocalScanModal() {
    soundFX.pipe();
    $('localScanModal').classList.remove('hidden');
    await runLocalMachineScan();
  }

  async function runLocalMachineScan() {
    const srcEl = $('localScanSources');
    const candEl = $('localScanCandidates');
    const confirmBtn = $('btnConfirmImportLocal');
    confirmBtn.disabled = true;
    srcEl.innerHTML = `<div class="muted small">${pxIcon('clock', 13)} 正在并发扫描 Ollama、LM Studio、llama.cpp / vLLM、Shell 环境变量与 GitHub CLI…</div>`;
    candEl.innerHTML = '';

    try {
      const res = await api('/api/integrate/scan-local');
      state.localScanResult = res;
      srcEl.innerHTML = (res.sources || []).map((s) => `
        <div class="local-src-chip ${s.available ? 'ok' : ''}">
          <div style="display:flex;justify-content:space-between;align-items:center;gap:6px;margin-bottom:3px">
            <strong>${esc(s.source)}</strong>
            <span class="badge ${s.available ? 'badge-green' : 'badge-neutral'}">${s.available ? `${s.found} 个` : '未发现'}</span>
          </div>
          <div class="muted small">${esc(s.detail)}</div>
        </div>
      `).join('');

      const cands = res.candidates || [];
      if (cands.length === 0) {
        candEl.innerHTML = '<div class="empty-state">本机未扫描到可收编的现有模型节点，请尝试右侧「Step 2 已有 Google/GitHub 免填表领 Key」或「万能粘贴入池」。</div>';
      } else {
        candEl.innerHTML = cands.map((c) => `
          <div class="magic-cand-row">
            <div>
              <strong>${esc(c.name)}</strong>
              <span class="badge badge-neutral">${esc(c.source)}</span>
              <span class="badge badge-gold">${esc((c.tier || 't2').toUpperCase())}</span>
              <div class="muted small">${esc(c.model)} · ${esc(c.base_url)}${c.api_key_preview ? ` · Key: ${esc(c.api_key_preview)}` : ''}</div>
            </div>
            <span class="badge ${c.already_in_pool ? 'badge-neutral' : 'badge-green'}">${c.already_in_pool ? '已在池中' : '待收编'}</span>
          </div>
        `).join('');
      }
      confirmBtn.disabled = (res.new_importable || 0) === 0;
      confirmBtn.innerHTML = `${pxIcon('import', 14)}<span>${res.new_importable > 0 ? `一键收编全部 ${res.new_importable} 个新节点` : '全部节点已在池中'}</span>`;
      if (res.new_importable > 0) soundFX.coin();
    } catch (e) {
      soundFX.bump();
      srcEl.innerHTML = `<div class="muted small">扫描失败：${esc(e.message)}</div>`;
    }
  }

  async function confirmImportLocalScan() {
    const btn = $('btnConfirmImportLocal');
    btn.disabled = true;
    try {
      const res = await api('/api/integrate/import-local', { method: 'POST', body: JSON.stringify({}) });
      $('localScanModal').classList.add('hidden');
      soundFX.stageClear();
      fxEngine.spawnBurst(window.innerWidth * 0.5, 170, 32, 'clear');
      toast(`全机收编完成：新增 ${res.imported} 个节点（跳过重复 ${res.skipped} 个）！`, 'ok', 'import');
      await loadAll(true);
      if (res.imported > 0) switchTab('pool', false);
    } catch (e) {
      soundFX.bump();
      toast(`导入失败：${e.message}`, 'err', 'cross');
    } finally {
      btn.disabled = false;
    }
  }

  // --- Magic Paste Smart Onboarding ---
  function openMagicPasteModal(prefillText = '') {
    soundFX.pipe();
    $('magicPasteInput').value = prefillText || '';
    $('magicParsePreview').classList.add('hidden');
    $('btnMagicImportConfirm').disabled = true;
    state.lastMagicParse = null;
    $('magicPasteModal').classList.remove('hidden');
    if (prefillText && prefillText.trim()) {
      runMagicParseNow();
    } else {
      setTimeout(() => $('magicPasteInput').focus(), 60);
    }
  }

  function scheduleMagicParse() {
    clearTimeout(state.magicParseTimer);
    state.magicParseTimer = setTimeout(runMagicParseNow, 220);
  }

  async function runMagicParseNow() {
    const raw = $('magicPasteInput').value.trim();
    const previewBox = $('magicParsePreview');
    const confirmBtn = $('btnMagicImportConfirm');
    if (!raw) {
      previewBox.classList.add('hidden');
      confirmBtn.disabled = true;
      state.lastMagicParse = null;
      return;
    }
    try {
      const res = await api('/api/providers/magic-parse', {
        method: 'POST',
        body: JSON.stringify({ raw_text: raw }),
      });
      state.lastMagicParse = res;
      previewBox.classList.remove('hidden');
      $('magicParseSummary').textContent = res.summary || '';
      const cands = res.candidates || [];
      $('magicParseCards').innerHTML = cands.map((c) => `
        <div class="magic-cand-row">
          <div>
            <strong>${esc(c.name)}</strong>
            <span class="badge badge-gold">${esc((c.tier || 't2').toUpperCase())}</span>
            <span class="badge ${c.use_proxy ? 'badge-blue' : 'badge-green'}">${c.use_proxy ? '代理' : '直连'}</span>
            <div class="muted small">${esc(c.model)} · Key: ${esc(c.api_key_preview || '免密')}</div>
          </div>
          <span class="badge badge-neutral">${esc(c.vendor_label || c.vendor)}</span>
        </div>
      `).join('');
      confirmBtn.disabled = cands.length === 0 && !res.openrouter_auto_sync;
    } catch (e) {
      previewBox.classList.remove('hidden');
      $('magicParseSummary').textContent = `解析出错：${e.message}`;
      $('magicParseCards').innerHTML = '';
      confirmBtn.disabled = true;
    }
  }

  async function executeMagicImport(rawText, autoProbe = true) {
    const res = await api('/api/providers/magic-import', {
      method: 'POST',
      body: JSON.stringify({ raw_text: rawText, auto_sync_openrouter: true, max_openrouter_sync: 8 }),
    });
    soundFX.stageClear();
    fxEngine.spawnBurst(window.innerWidth * 0.5, 160, 32, 'coins');
    const extraOR = res.openrouter_synced > 0 ? `（含 OpenRouter 自动同步 ${res.openrouter_synced} 个免费模型）` : '';
    toast(`万能入池成功：新增 ${res.imported} 个节点${extraOR}${res.skipped ? `，跳过重复 ${res.skipped} 个` : ''}！`, 'ok', 'bolt');
    await loadAll(true);
    if (res.imported > 0) {
      switchTab('pool', false);
      if (autoProbe) {
        setTimeout(() => runProbeAll(), 350);
      }
    }
    return res;
  }

  // --- Opt-In Clipboard Key Catcher ---
  const KNOWN_KEY_RE = /(sk-or-v1-[A-Za-z0-9_-]{16,}|AIza[0-9A-Za-z_-]{25,}|gsk_[A-Za-z0-9_-]{20,}|csk-[A-Za-z0-9_-]{20,}|nvapi-[A-Za-z0-9_-]{20,}|(?:github_pat_|ghp_)[A-Za-z0-9_]{20,}|\bms-[A-Za-z0-9-]{16,}\b)/;

  async function checkClipboardForKey(manual = false) {
    if (!navigator.clipboard || !navigator.clipboard.readText) {
      if (manual) openMagicPasteModal('');
      return;
    }
    try {
      const text = (await navigator.clipboard.readText() || '').trim();
      if (!text) {
        if (manual) {
          toast('剪贴板为空，请先复制 Key 或直接粘贴到万能粘贴框', 'gold', 'clone');
          openMagicPasteModal('');
        }
        return;
      }
      if (!KNOWN_KEY_RE.test(text) && !manual) return;
      if (!manual && text === state.lastCaughtClipboard) return;

      const parsed = await api('/api/providers/magic-parse', {
        method: 'POST',
        body: JSON.stringify({ raw_text: text }),
      });
      if ((parsed.candidates || []).length === 0 && !parsed.openrouter_auto_sync) {
        if (manual) {
          toast('剪贴板内容未识别出已知 Key，已打开万能粘贴框', 'gold', 'clone');
          openMagicPasteModal(text);
        }
        return;
      }
      state.lastCaughtClipboard = text;
      state.caughtClipboardText = text;
      const vendors = (parsed.detected_vendors || []).join(' / ') || 'API Key';
      $('clipboardCatchTitle').textContent = `检测到剪贴板中的 ${vendors} Key！`;
      $('clipboardCatchDesc').textContent = parsed.summary || '点一下即可按最优档位批量入池并自动体检';
      $('clipboardCatchBanner').classList.remove('hidden');
      soundFX.coin();
    } catch (_) {
      // WKWebView or browser denied silent clipboard read -> cleanly fall back to Magic Paste modal on manual click
      if (manual) {
        toast('浏览器限制自动读取剪贴板，请在万能粘贴框中直接按 Cmd+V 粘贴', 'gold', 'clone');
        openMagicPasteModal('');
      }
    }
  }

  // --- Config Backup Export & Import ---
  async function exportConfigBackup(includeKeys) {
    soundFX.click();
    try {
      const resp = await fetch(`/api/config/export?include_keys=${includeKeys ? 'true' : 'false'}`);
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
      const blob = await resp.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      const stamp = new Date().toISOString().slice(0, 16).replace(/[:T]/g, '-');
      a.download = `llm-hub-backup-${includeKeys ? 'full' : 'redacted'}-${stamp}.json`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      soundFX.coin();
      toast(includeKeys ? '已导出完整配置备份（含 Key，请妥善保管）' : '已导出脱敏配置备份（安全可分享）', 'ok', 'export');
    } catch (e) {
      soundFX.bump();
      toast(`导出失败：${e.message}`, 'err', 'cross');
    }
  }

  async function importConfigBackupFile(file) {
    if (!file) return;
    try {
      const text = await file.text();
      const parsed = JSON.parse(text);
      const res = await api('/api/config/import', {
        method: 'POST',
        body: JSON.stringify({ ...parsed, mode: 'merge' }),
      });
      soundFX.powerup();
      toast(`配置导入完成：新增 ${res.imported_providers}、更新 ${res.updated_providers} 个节点`, 'ok', 'import');
      $('settingsModal').classList.add('hidden');
      await loadAll(true);
    } catch (e) {
      soundFX.bump();
      toast(`导入备份失败：${e.message}`, 'err', 'cross');
    }
  }

  // --- Real-Time SSE Event Stream & Warp Pipe Burst Orbs ---
  function pulseWarpPipe(clientName, tierKey) {
    if (state.motion === 'reduced') return;
    const host = $('pipeBurstOrbs');
    if (!host) return;
    const bucket = classifyClientBucket(clientName);
    const inPaths = {
      agents: { d: 'M 0 46 C 68 46, 86 112, 148 112', fill: '#facc15' },
      apps: { d: 'M 0 132 C 66 132, 88 124, 148 124', fill: '#38bdf8' },
      local: { d: 'M 0 206 C 72 206, 94 138, 148 136', fill: '#4ade80' },
    };
    const outPaths = {
      t1: { d: 'M 212 108 C 276 108, 286 42, 360 42', fill: '#facc15' },
      t2: { d: 'M 212 120 C 272 120, 288 120, 360 120', fill: '#ef4444' },
      t3: { d: 'M 212 132 C 276 132, 286 198, 360 198', fill: '#22c55e' },
    };

    const spawnOrb = (cfg, delayMs) => {
      if (!cfg) return;
      const ns = 'http://www.w3.org/2000/svg';
      const circle = document.createElementNS(ns, 'circle');
      circle.setAttribute('r', '7');
      circle.setAttribute('fill', cfg.fill);
      circle.setAttribute('stroke', '#ffffff');
      circle.setAttribute('stroke-width', '1.8');
      circle.setAttribute('class', 'pipe-burst-orb');
      const anim = document.createElementNS(ns, 'animateMotion');
      anim.setAttribute('dur', '0.55s');
      anim.setAttribute('begin', 'indefinite');
      anim.setAttribute('fill', 'freeze');
      anim.setAttribute('path', cfg.d);
      circle.appendChild(anim);
      host.appendChild(circle);
      setTimeout(() => {
        try { anim.beginElement(); } catch (_) {}
      }, delayMs);
      setTimeout(() => circle.remove(), delayMs + 650);
    };

    spawnOrb(inPaths[bucket] || inPaths.local, 0);
    spawnOrb(outPaths[(tierKey || 't2').toLowerCase()] || outPaths.t2, 320);
  }

  function scheduleSSERefresh() {
    clearTimeout(state.sseRefreshTimer);
    state.sseRefreshTimer = setTimeout(() => {
      if (document.visibilityState === 'visible') loadAll(true);
    }, 400);
  }

  function connectSSE() {
    if (typeof EventSource === 'undefined') return;
    if (state.sseSource) {
      try { state.sseSource.close(); } catch (_) {}
    }
    const badge = $('sseStatusBadge');
    const es = new EventSource('/api/events');
    state.sseSource = es;

    es.addEventListener('connected', () => {
      if (badge) {
        badge.textContent = 'SSE 实时流';
        badge.className = 'badge badge-green';
      }
    });

    es.addEventListener('request_completed', (ev) => {
      try {
        const data = JSON.parse(ev.data);
        const log = data.log;
        if (!log) return;
        pulseWarpPipe(log.client, log.actual_tier || log.resolved_tier);
        if (log.status >= 200 && log.status < 300) {
          const deltaCNY = Number(data.saved_cny || 0);
          if (deltaCNY > 0) {
            const nextToday = state.lastSavedCNY + deltaCNY;
            const nextTotal = state.lastTotalSavedCNY + deltaCNY;
            animateValue($('todaySavedCNY'), state.lastSavedCNY, nextToday, '', 2);
            animateValue($('hudCoinsSaved'), state.lastSavedCNY, nextToday, '¥', 2);
            animateValue($('totalSavedCNY'), state.lastTotalSavedCNY, nextTotal, '', 2);
            state.lastSavedCNY = nextToday;
            state.lastTotalSavedCNY = nextTotal;
          }
          if (!log.is_paid) {
            bumpCombo(1);
            soundFX.coin();
          }
        }
        if (state.overview) {
          const existing = state.overview.recent_logs || [];
          state.overview.recent_logs = [log, ...existing.filter((x) => x.id !== log.id)].slice(0, 30);
          renderRecentLogs(state.overview.recent_logs, state.overview.fx_rate_cny || 7.25);
        }
        scheduleSSERefresh();
      } catch (_) {}
    });

    es.addEventListener('provider_updated', () => scheduleSSERefresh());
    es.addEventListener('radar_updated', () => scheduleSSERefresh());

    es.onerror = () => {
      if (badge) {
        badge.textContent = 'SSE 重连中…';
        badge.className = 'badge badge-orange';
      }
      try { es.close(); } catch (_) {}
      state.sseSource = null;
      clearTimeout(state.sseReconnectTimer);
      state.sseReconnectTimer = setTimeout(connectSSE, 3500);
    };
  }

  async function setStrictZeroCost(enabled) {
    try {
      await api('/api/settings', { method: 'PUT', body: JSON.stringify({ strict_zero_cost: enabled }) });
      if (enabled) {
        soundFX.powerup();
        toast('已切换至 WORLD 0-¥「严格零成本铁闸」防误扣费！', 'ok', 'gate');
      } else {
        soundFX.pipe();
        toast('已切换至 WORLD ∞「降级续跑」模式', 'gold', 'globe');
      }
      await loadAll(true);
    } catch (err) {
      soundFX.bump();
      toast(`切换失败：${err.message}`, 'err', 'cross');
      $('strictZeroCostToggle').checked = !enabled;
    }
  }

  // =========================================================================
  // 16. Connect Snippets & Playground
  // =========================================================================
  function renderConnectSnippets() {
    const origin = window.location.origin;
    const baseV1 = `${origin}/v1`;
    $('connectBaseUrlPill').textContent = baseV1;

    if ($('snippetClaude')) {
      $('snippetClaude').textContent = `# Claude Code / Anthropic SDK（支持自动桥接免费 OpenAI 节点）
export ANTHROPIC_BASE_URL="${origin}"
export ANTHROPIC_AUTH_TOKEN="sk-claude"
export ANTHROPIC_MODEL="tier-t1"   # 可选 tier-t1 / tier-t2 / tier-t3 / tier-auto`;
    }

    if ($('snippetOpenAI')) {
      $('snippetOpenAI').textContent = `{
  "provider": "openai-compatible",
  "base_url": "${baseV1}",
  "api_key": "sk-cursor",
  "models": {
    "reasoning": "tier-t1",
    "tools": "tier-t2",
    "fast": "tier-t3",
    "auto": "tier-auto"
  }
}`;
    }

    if ($('snippetCurl')) {
      $('snippetCurl').textContent = `# OpenAI 格式调用（自动统计到 Aider / 自定义应用）
curl ${baseV1}/chat/completions \\
  -H "Authorization: Bearer sk-aider" \\
  -H "Content-Type: application/json" \\
  -d '{"model":"tier-auto","messages":[{"role":"user","content":"Hello LLM Hub!"}]}'

# Anthropic 格式调用（自动桥接免费 OpenAI 节点）
curl ${baseV1}/messages \\
  -H "x-api-key: sk-claude" \\
  -H "anthropic-version: 2023-06-01" \\
  -H "Content-Type: application/json" \\
  -d '{"model":"tier-t2","max_tokens":256,"messages":[{"role":"user","content":"Hi"}]}'`;
    }

    const sel = $('pgModel');
    const curVal = sel.value || 'tier-auto';
    const baseOpts = [
      { v: 'tier-auto', t: 'tier-auto（智能选档）' },
      { v: 'tier-t1', t: 'tier-t1（无敌星 · 强推理 / 规划池）' },
      { v: 'tier-t2', t: 'tier-t2（超级蘑菇 · 工具调用主力池）' },
      { v: 'tier-t3', t: 'tier-t3（金币体力 · 零成本 / 极速 / 本地池）' },
    ];
    const provOpts = state.providers.filter((p) => p.enabled).map((p) => ({
      v: `provider:${p.id}`,
      t: `指定节点 · ${p.name} (${p.model})`,
    }));
    sel.innerHTML = [...baseOpts, ...provOpts].map((o) => `<option value="${esc(o.v)}">${esc(o.t)}</option>`).join('');
    if ([...sel.options].some((o) => o.value === curVal)) sel.value = curVal;
  }

  async function runPlayground() {
    const btn = $('btnRunPlayground');
    const origHTML = btn.innerHTML;
    btn.disabled = true;
    btn.innerHTML = `${pxIcon('bolt', 14)}<span>试跑中…</span>`;
    soundFX.click();
    try {
      const res = await fetch('/api/playground', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          model: $('pgModel').value,
          prompt: $('pgPrompt').value,
          with_tool: $('pgWithTool').checked,
          client: 'Local',
        }),
      });
      const data = await res.json();
      const ok = data.status >= 200 && data.status < 300;
      $('pgResultBox').classList.remove('hidden');
      $('pgResultMeta').innerHTML = `
        <span class="badge ${ok ? 'badge-green' : 'badge-red'}">HTTP ${data.status}</span>
        ${data.provider ? `<span class="badge badge-gold">命中：${esc(data.provider)}</span>` : ''}
        ${data.tier ? `<span class="badge badge-blue">档位：${esc(data.tier.toUpperCase())}</span>` : ''}
        <span class="badge badge-neutral">耗时 ${data.latency_ms}ms</span>
      `;
      let display = data.raw || '';
      if (data.response?.choices?.[0]?.message) {
        const msg = data.response.choices[0].message;
        const parts = [];
        if (msg.reasoning_content) parts.push(`[思考过程]\n${msg.reasoning_content}`);
        if (msg.content) parts.push(msg.content);
        if (msg.tool_calls?.length) parts.push(`[结构化 Tool Calls]\n${JSON.stringify(msg.tool_calls, null, 2)}`);
        display = parts.join('\n\n') || JSON.stringify(data.response, null, 2);
      } else if (data.response) {
        display = JSON.stringify(data.response, null, 2);
      }
      $('pgResultBody').textContent = display;

      if (ok) {
        soundFX.coin();
        bumpCombo(1);
        const rect = btn.getBoundingClientRect();
        fxEngine.spawnBurst(rect.left + rect.width / 2, rect.top, 16, 'coins');
      } else {
        soundFX.bump();
      }
      await loadAll(true);
    } catch (e) {
      soundFX.bump();
      toast(`试跑异常：${e.message}`, 'err', 'cross');
    } finally {
      btn.disabled = false;
      btn.innerHTML = origHTML;
    }
  }

  // =========================================================================
  // 17. Event Wiring & Boot
  // =========================================================================
  function bindEvents() {
    // Unlock Web Audio cleanly on first user gesture
    const unlockOnce = () => {
      soundFX.unlock();
      window.removeEventListener('pointerdown', unlockOnce);
      window.removeEventListener('keydown', unlockOnce);
    };
    window.addEventListener('pointerdown', unlockOnce, { passive: true });
    window.addEventListener('keydown', unlockOnce, { passive: true });

    // Navigation Tabs
    document.querySelectorAll('.nav-tab').forEach((btn) => {
      btn.addEventListener('click', () => switchTab(btn.dataset.tab));
    });

    // HUD Controls
    $('btnQuestionBlock').addEventListener('click', hitQuestionBlock);
    $('btnWorldMode').addEventListener('click', () => {
      const next = !Boolean(state.overview?.strict_zero_cost);
      setStrictZeroCost(next);
    });
    $('btnCoinRush').addEventListener('click', () => coinRush.open());
    $('btnQuickCoinRush')?.addEventListener('click', () => coinRush.open());
    $('btnAchievements').addEventListener('click', () => {
      soundFX.pipe();
      renderAchievementModal();
      $('achievementModal').classList.remove('hidden');
    });
    $('closeAchModal').addEventListener('click', () => $('achievementModal').classList.add('hidden'));
    $('achievementModal').addEventListener('click', (e) => {
      if (e.target === $('achievementModal')) $('achievementModal').classList.add('hidden');
    });

    $('btnFontToggle').addEventListener('click', toggleFontMode);
    $('btnSound').addEventListener('click', toggleSound);
    $('btnMotion').addEventListener('click', toggleMotion);
    $('btnTheme').addEventListener('click', toggleTheme);
    $('btnSettings').addEventListener('click', openSettingsModal);
    $('closeSettingsModal').addEventListener('click', () => $('settingsModal').classList.add('hidden'));
    $('cancelSettingsModal').addEventListener('click', () => $('settingsModal').classList.add('hidden'));
    $('settingsForm').addEventListener('submit', submitSettingsForm);

    // Toy A: 3-Brick Mario Smash Strip
    document.querySelectorAll('#marioBrickRow .smash-brick-btn').forEach((btn) => {
      btn.addEventListener('click', () => {
        const idx = Number(btn.getAttribute('data-brick-idx') || 0);
        hitSmashBrick(idx, btn);
      });
    });

    // Toy B: Coin Rush Mini-Stage Events
    coinRush.bindGameEvents();

    // Mascot Buddy
    $('btnMascotClick').addEventListener('click', clickMascot);
    $('btnMascotToggle').addEventListener('click', (e) => {
      e.stopPropagation();
      soundFX.click();
      state.mascotMinimized = !state.mascotMinimized;
      localStorage.setItem('llmhub_mascot_min', state.mascotMinimized ? '1' : '0');
      $('mascotBuddy').classList.toggle('minimized', state.mascotMinimized);
    });

    // Warp-Pipe Click Shortcuts
    $('pipeAgentsCard')?.addEventListener('click', () => switchTab('connect'));
    $('pipeAppsCard')?.addEventListener('click', () => switchTab('connect'));
    $('pipeLocalCard')?.addEventListener('click', () => switchTab('connect'));
    document.querySelectorAll('[data-jump-tier]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const tier = btn.getAttribute('data-jump-tier');
        switchTab('pool');
        setTimeout(() => {
          const el = $(`pool-group-${tier}`);
          if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' });
        }, 60);
      });
    });

    // Strict Zero Cost Switch
    $('strictZeroCostToggle').addEventListener('change', (e) => {
      setStrictZeroCost(e.target.checked);
    });

    // Hero & Radar & Pool Actions
    $('btnHeroRefreshRadar').addEventListener('click', refreshRadarWithCoins);
    $('btnRefreshRadar').addEventListener('click', refreshRadarWithCoins);
    $('btnRadarDetectProxy')?.addEventListener('click', () => detectSystemProxy(true));
    $('btnPingTemplates')?.addEventListener('click', () => pingTemplates(false));
    $('btnSettingsDetectProxy')?.addEventListener('click', () => detectSystemProxy(false));
    $('btnHeroAddProvider').addEventListener('click', () => openProviderModal({}));
    $('btnAddProvider').addEventListener('click', () => openProviderModal({}));
    $('btnProbeAll')?.addEventListener('click', runProbeAll);
    $('btnDiscoverModels')?.addEventListener('click', discoverProviderModels);
    $('pfDiscoverSearch')?.addEventListener('input', renderDiscoveredModelsList);

    // Universal Local Scanner & Connect Actions
    $('btnHeroScanLocal')?.addEventListener('click', openLocalScanModal);
    $('btnRadarScanLocal')?.addEventListener('click', openLocalScanModal);
    $('btnConnectScanLocal')?.addEventListener('click', openLocalScanModal);
    $('btnConnectMagicPaste')?.addEventListener('click', () => openMagicPasteModal(''));
    $('closeLocalScanModal')?.addEventListener('click', () => $('localScanModal').classList.add('hidden'));
    $('btnRescanLocal')?.addEventListener('click', runLocalMachineScan);
    $('btnConfirmImportLocal')?.addEventListener('click', confirmImportLocalScan);

    // Magic Paste & Opt-In Clipboard Key Catcher
    $('btnHeroMagicPaste')?.addEventListener('click', () => openMagicPasteModal(''));
    $('btnRadarOpenMagicPaste')?.addEventListener('click', () => openMagicPasteModal(''));
    $('btnPoolMagicPaste')?.addEventListener('click', () => openMagicPasteModal(''));
    $('btnRadarReadClipboard')?.addEventListener('click', () => checkClipboardForKey(true));
    $('closeMagicPasteModal')?.addEventListener('click', () => $('magicPasteModal').classList.add('hidden'));
    $('cancelMagicPasteModal')?.addEventListener('click', () => $('magicPasteModal').classList.add('hidden'));
    $('magicPasteInput')?.addEventListener('input', scheduleMagicParse);
    $('btnMagicPasteFromClip')?.addEventListener('click', async () => {
      try {
        const text = await navigator.clipboard.readText();
        if (text) {
          $('magicPasteInput').value = text;
          runMagicParseNow();
        }
      } catch (_) {
        toast('请在文本框中按 Cmd+V 直接粘贴', 'gold', 'clone');
      }
    });
    $('btnMagicImportConfirm')?.addEventListener('click', async () => {
      const raw = $('magicPasteInput').value.trim();
      if (!raw) return;
      const btn = $('btnMagicImportConfirm');
      btn.disabled = true;
      try {
        await executeMagicImport(raw, $('magicAutoProbeCheck').checked);
        $('magicPasteModal').classList.add('hidden');
      } catch (e) {
        soundFX.bump();
        toast(`万能入池失败：${e.message}`, 'err', 'cross');
      } finally {
        btn.disabled = false;
      }
    });

    document.querySelectorAll('#lazyQuickstartCard [data-watch-clipboard]').forEach((a) => {
      a.addEventListener('click', () => {
        state.watchingClipboardUntil = Date.now() + 5 * 60 * 1000;
      });
    });
    window.addEventListener('focus', () => {
      if (Date.now() < state.watchingClipboardUntil) {
        checkClipboardForKey(false);
      }
    });
    $('btnClipboardCatchImport')?.addEventListener('click', async () => {
      const raw = state.caughtClipboardText;
      $('clipboardCatchBanner').classList.add('hidden');
      if (!raw) return;
      try {
        await executeMagicImport(raw, true);
      } catch (e) {
        soundFX.bump();
        toast(`批量入池失败：${e.message}`, 'err', 'cross');
      }
    });
    $('btnClipboardCatchEdit')?.addEventListener('click', () => {
      $('clipboardCatchBanner').classList.add('hidden');
      openMagicPasteModal(state.caughtClipboardText || '');
    });
    $('btnClipboardCatchClose')?.addEventListener('click', () => {
      $('clipboardCatchBanner').classList.add('hidden');
    });

    // Config Export & Import
    $('btnExportRedacted')?.addEventListener('click', () => exportConfigBackup(false));
    $('btnExportFull')?.addEventListener('click', () => exportConfigBackup(true));
    $('btnImportBackup')?.addEventListener('click', () => $('importBackupFile')?.click());
    $('importBackupFile')?.addEventListener('change', (e) => {
      const file = e.target.files?.[0];
      if (file) importConfigBackupFile(file);
      e.target.value = '';
    });

    $('btnRefreshLogs').addEventListener('click', () => {
      soundFX.click();
      loadAll(false);
    });

    $('closeProviderModal').addEventListener('click', () => $('providerModal').classList.add('hidden'));
    $('cancelProviderModal').addEventListener('click', () => $('providerModal').classList.add('hidden'));
    $('providerForm').addEventListener('submit', submitProviderForm);

    $('btnSyncOpenRouter').addEventListener('click', () => {
      soundFX.pipe();
      $('syncORKey').value = '';
      $('syncModal').classList.remove('hidden');
    });
    $('closeSyncModal').addEventListener('click', () => $('syncModal').classList.add('hidden'));
    $('cancelSyncModal').addEventListener('click', () => $('syncModal').classList.add('hidden'));
    $('syncForm').addEventListener('submit', submitSyncOpenRouter);

    $('orSearchInput').addEventListener('input', renderRadar);
    $('orToolOnlyCheck').addEventListener('change', renderRadar);
    $('btnRefreshPromos')?.addEventListener('click', refreshPromos);
    $('btnTogglePromoParser')?.addEventListener('click', () => {
      soundFX.pipe();
      const drawer = $('promoParserDrawer');
      if (drawer) {
        drawer.classList.toggle('hidden');
        if (!drawer.classList.contains('hidden')) $('promoParserInput')?.focus();
      }
    });
    $('btnClosePromoParser')?.addEventListener('click', () => $('promoParserDrawer')?.classList.add('hidden'));
    $('btnPromoFillSample')?.addEventListener('click', () => {
      soundFX.click();
      if ($('promoParserInput')) {
        $('promoParserInput').value = `1. 某云新用户送 3000 积分（TokenPlan 预付费），API 地址 https://maas-api.antdigital.com/v1 支持 Ling-3.2-flash / DeepSeek-R1。注意：积分归零后会继续扣费，务必加防扣费锁！\n\n2. 某平台周末限免 1 亿 GLM-5.4 Token，12月28日 09:00 过期作废，先用完不浪费。`;
      }
    });
    $('btnPromoParsePreview')?.addEventListener('click', () => runPromoTextParse(false));
    $('btnPromoParseSave')?.addEventListener('click', () => runPromoTextParse(true));
    $('chkHideExpiredPromos')?.addEventListener('change', (e) => {
      state.hideExpiredPromos = !!e.target.checked;
      renderPromos();
    });
    $('templateRegionFilters').querySelectorAll('.pill').forEach((pill) => {
      pill.addEventListener('click', () => {
        soundFX.click();
        $('templateRegionFilters').querySelectorAll('.pill').forEach((p) => p.classList.remove('active'));
        pill.classList.add('active');
        state.regionFilter = pill.dataset.region;
        renderRadar();
      });
    });

    document.querySelectorAll('[data-copy]').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const text = $(btn.getAttribute('data-copy')).textContent;
        try {
          await navigator.clipboard.writeText(text);
          soundFX.coin();
          toast('配置已复制到剪贴板', 'ok', 'coin');
        } catch (_) {
          soundFX.bump();
          toast('复制失败，请手动选中复制', 'err', 'cross');
        }
      });
    });

    $('btnRunPlayground').addEventListener('click', runPlayground);

    // Close modals with Escape key
    window.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        if (coinRush.isOpen()) coinRush.close();
        ['providerModal', 'settingsModal', 'syncModal', 'achievementModal', 'magicPasteModal', 'localScanModal'].forEach((id) => {
          $(id)?.classList.add('hidden');
        });
      }
    });

    // Expose hook for native macOS menu bar "刷新免费雷达" action
    window.__llmHubRefreshRadar = refreshRadarWithCoins;
  }

  async function boot() {
    initPreferences();
    bindEvents();
    const finishSplash = showCoinSplash(
      ['正在热身省钱管道… 汇聚全球免费额度', '校对 T1 / T2 / T3 能量池与零点回血…', '省钱街机主机就绪 100%'],
      'WORLD 0-¥ · 本地大模型免费额度聚能中台'
    );
    const minDuration = new Promise((resolve) => setTimeout(resolve, 1180));
    await Promise.all([loadAll(true), minDuration]);
    finishSplash();
    connectSSE();

    // Periodic lightweight refresh every 15s (complementing real-time SSE)
    setInterval(() => {
      if (document.visibilityState === 'visible') {
        loadAll(true);
      }
    }, 15000);
  }

  boot();
})();
