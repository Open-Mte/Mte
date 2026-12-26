// MTE Official Website — WebGL Sandstorm Particle Intro Animation
// Shares the exact Sandstorm vortex physics (swirl + spread + cubic ease + micro-grain merge)
// as particle-scroll.js: ~3,800 GPU gl.POINTS swirl in to form MTE's folded-ribbon "M" mark,
// crystallize briefly, then disperse in a sandstorm gust into the live Hero & Workbench.

const VERT_SRC = `
precision mediump float;

attribute vec2 a_home;    // centered target position in CSS px relative to viewport center
attribute vec3 a_color;   // authentic MTE ribbon gradient RGB
attribute vec4 a_seed;    // h1(stagger), h2(angle/swirl), h3(phase), h4(reach)

uniform vec2 u_res;
uniform float u_dpr;
uniform float u_in;       // 0..1 gather progress
uniform float u_out;      // 0..1 disperse progress
uniform float u_time;
uniform float u_spread;
uniform float u_swirl;

varying vec3 v_color;
varying float v_alpha;
varying float v_merge;

const float PI = 3.14159265359;

void main() {
  float h1 = a_seed.x;
  float h2 = a_seed.y;
  float h3 = a_seed.z;
  float h4 = a_seed.w;

  // Per-grain staggered gather (0 -> 1)
  float stagIn = h1 * 0.42;
  float tIn = clamp((u_in - stagIn) / max(1.0 - stagIn, 0.001), 0.0, 1.0);
  float eIn = 1.0 - pow(1.0 - tIn, 3.0);

  // Per-grain staggered dispersion (0 -> 1)
  float stagOut = (1.0 - h1) * 0.36;
  float tOut = clamp((u_out - stagOut) / max(1.0 - stagOut, 0.001), 0.0, 1.0);
  float eOut = tOut * tOut * (2.2 - 1.2 * tOut);

  // Radial scatter vector matching Sandstorm power distribution
  float ang = h2 * 6.2831853 + h3 * 1.4;
  vec2 dir = vec2(cos(ang), sin(ang));
  vec2 perp = vec2(-dir.y, dir.x);
  float reach = 0.14 + 0.86 * pow(h4, 1.85);

  // Gather flight: swirl in from wide sandstorm vortex to MTE "M" home
  float remIn = 1.0 - eIn;
  vec2 gatherOff = dir * u_spread * reach * remIn;
  gatherOff += perp * ((h2 - 0.5) * 2.0) * u_swirl * sin(eIn * PI);

  // Disperse flight: sweep outward & slightly upward in a sandstorm gust into the Hero
  vec2 gustDir = normalize(dir + vec2(0.32, -0.45));
  vec2 disperseOff = gustDir * (u_spread * 1.15 * reach) * eOut;
  disperseOff += perp * ((h3 - 0.5) * 2.0) * (u_swirl * 0.85) * sin(eOut * PI);

  // Subtle organic wind shimmer while hovering
  float shimmerAmp = (remIn + eOut) * 10.0 + 0.55;
  vec2 wind = vec2(
    sin(u_time * (3.2 + h2 * 3.5) + h3 * 30.0),
    cos(u_time * (2.8 + h3 * 3.2) + h2 * 30.0)
  ) * shimmerAmp;

  vec2 center = u_res * 0.5;
  vec2 pos = center + a_home + gatherOff + disperseOff + wind;

  vec2 ndc = (pos / u_res) * 2.0 - 1.0;
  ndc.y = -ndc.y;
  gl_Position = vec4(ndc, 0.0, 1.0);

  // Fine sand grain size that sharpens on crystallize and softens on gust
  float crystal = eIn * (1.0 - eOut);
  float pxSize = mix(1.35, 2.55, crystal);
  gl_PointSize = clamp(pxSize * u_dpr, 1.3, 6.0);

  float aIn = smoothstep(0.0, 0.24, tIn);
  float aOut = 1.0 - smoothstep(0.35, 1.0, tOut);
  v_alpha = aIn * aOut * mix(0.75, 1.0, crystal);
  v_merge = smoothstep(0.72, 0.96, crystal);
  v_color = a_color;
}
`;

const FRAG_SRC = `
precision mediump float;

varying vec3 v_color;
varying float v_alpha;
varying float v_merge;

void main() {
  if (v_alpha <= 0.01) discard;
  vec2 o = gl_PointCoord - 0.5;
  float circle = 1.0 - smoothstep(0.24, 0.5, length(o));
  float mask = mix(circle, 1.0, v_merge);
  float a = v_alpha * mask;
  if (a <= 0.01) discard;
  gl_FragColor = vec4(v_color, a);
}
`;

function seededHash(n) {
  const x = Math.sin(n * 127.1 + 311.7) * 43758.5453123;
  return x - Math.floor(x);
}

// Rasterize MTE's exact folded-ribbon "M" mark on a tiny 128x128 canvas and sample colored grains
function sampleRibbonM(isDark) {
  const S = 128;
  const off = document.createElement('canvas');
  off.width = S;
  off.height = S;
  const ctx = off.getContext('2d');
  if (!ctx) return new Float32Array(0);

  ctx.clearRect(0, 0, S, S);
  ctx.save();
  ctx.scale(S / 24, S / 24);

  // Left upright leg + left-to-center fold (rich MTE cobalt)
  const gLeft = ctx.createLinearGradient(2, 4, 13, 19);
  gLeft.addColorStop(0, isDark ? '#3b8bff' : '#0f56e8');
  gLeft.addColorStop(1, isDark ? '#1458e8' : '#083db8');
  ctx.fillStyle = gLeft;
  ctx.beginPath();
  ctx.moveTo(1.5, 8.2);
  ctx.quadraticCurveTo(1.5, 7.2, 2.3, 6.6);
  ctx.lineTo(5.6, 4.3);
  ctx.quadraticCurveTo(6.6, 3.6, 7.5, 4.7);
  ctx.lineTo(12.2, 11.2);
  ctx.lineTo(12.2, 18.6);
  ctx.quadraticCurveTo(11.6, 19.2, 10.9, 18.4);
  ctx.lineTo(5.6, 12.1);
  ctx.lineTo(5.6, 18.8);
  ctx.quadraticCurveTo(5.6, 19.8, 4.6, 19.8);
  ctx.lineTo(2.5, 19.8);
  ctx.quadraticCurveTo(1.5, 19.8, 1.5, 18.8);
  ctx.closePath();
  ctx.fill();

  // Right upright leg (deep sapphire)
  const gRightLeg = ctx.createLinearGradient(18, 6, 22, 20);
  gRightLeg.addColorStop(0, isDark ? '#1a56d6' : '#0a3aa8');
  gRightLeg.addColorStop(1, isDark ? '#0e3a9e' : '#06287d');
  ctx.fillStyle = gRightLeg;
  ctx.beginPath();
  ctx.roundRect(18.3, 7.2, 4.2, 12.6, 1.1);
  ctx.fill();

  // Overlapping bright cerulean diagonal ribbon (signature MTE icon fold!)
  const gDiag = ctx.createLinearGradient(11, 18, 20, 4.5);
  gDiag.addColorStop(0, isDark ? '#16a6ff' : '#0095ff');
  gDiag.addColorStop(0.55, isDark ? '#38d3ff' : '#12beff');
  gDiag.addColorStop(1, isDark ? '#7ce6ff' : '#35ccff');
  ctx.fillStyle = gDiag;
  ctx.beginPath();
  ctx.moveTo(10.6, 17.6);
  ctx.lineTo(17.1, 4.7);
  ctx.quadraticCurveTo(17.9, 3.6, 19.0, 4.3);
  ctx.lineTo(22.1, 6.6);
  ctx.quadraticCurveTo(22.9, 7.2, 22.3, 8.3);
  ctx.lineTo(13.3, 18.4);
  ctx.quadraticCurveTo(12.0, 19.6, 10.6, 17.6);
  ctx.closePath();
  ctx.fill();

  ctx.restore();

  const img = ctx.getImageData(0, 0, S, S).data;
  const verts = [];
  const scalePx = Math.min(window.innerWidth, window.innerHeight) < 640 ? 116 : 156;
  const step = 2; // crisp ~3,400–4,200 particles
  let seq = 1;

  for (let y = 0; y < S; y += step) {
    for (let x = 0; x < S; x += step) {
      const idx = (y * S + x) * 4;
      const a = img[idx + 3];
      if (a < 110) continue;

      const s = seq++;
      const jx = (seededHash(s * 1.31) - 0.5) * 1.4;
      const jy = (seededHash(s * 2.47) - 0.5) * 1.4;
      const hx = ((x + jx) / S - 0.5) * scalePx;
      const hy = ((y + jy) / S - 0.5) * scalePx - 14;

      // Boost subtle highlights so grains sparkle nicely against paper/obsidian
      const r = img[idx] / 255;
      const g = img[idx + 1] / 255;
      const b = img[idx + 2] / 255;

      verts.push(
        hx,
        hy,
        r,
        g,
        b,
        seededHash(s * 3.17),
        seededHash(s * 4.53),
        seededHash(s * 5.89),
        seededHash(s * 6.73)
      );
    }
  }

  return new Float32Array(verts);
}

export function initIntroParticleSplash(isDark) {
  const splash = document.getElementById('intro-splash');
  const canvas = document.getElementById('intro-particle-canvas');
  if (!splash) {
    document.documentElement.classList.add('intro-done');
    return;
  }

  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  const skip = document.documentElement.dataset.skipIntro === '1';
  if (reduced || skip || !canvas) {
    delete document.documentElement.dataset.skipIntro;
    splash.remove();
    document.documentElement.classList.add('intro-done');
    return;
  }

  const gl = canvas.getContext('webgl', {
    alpha: true,
    antialias: false,
    depth: false,
    stencil: false,
    premultipliedAlpha: false,
    powerPreference: 'high-performance',
  });

  if (!gl) {
    splash.remove();
    document.documentElement.classList.add('intro-done');
    return;
  }

  const compile = (type, src) => {
    const sh = gl.createShader(type);
    gl.shaderSource(sh, src);
    gl.compileShader(sh);
    if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) {
      gl.deleteShader(sh);
      return null;
    }
    return sh;
  };

  const vs = compile(gl.VERTEX_SHADER, VERT_SRC);
  const fs = compile(gl.FRAGMENT_SHADER, FRAG_SRC);
  if (!vs || !fs) {
    splash.remove();
    document.documentElement.classList.add('intro-done');
    return;
  }

  const program = gl.createProgram();
  gl.attachShader(program, vs);
  gl.attachShader(program, fs);
  gl.linkProgram(program);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    splash.remove();
    document.documentElement.classList.add('intro-done');
    return;
  }

  gl.useProgram(program);
  gl.enable(gl.BLEND);
  gl.blendFuncSeparate(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA, gl.ONE, gl.ONE_MINUS_SRC_ALPHA);

  const data = sampleRibbonM(isDark);
  const count = data.length / 9;
  const buf = gl.createBuffer();
  gl.bindBuffer(gl.ARRAY_BUFFER, buf);
  gl.bufferData(gl.ARRAY_BUFFER, data, gl.STATIC_DRAW);

  const stride = 9 * 4;
  const locHome = gl.getAttribLocation(program, 'a_home');
  const locColor = gl.getAttribLocation(program, 'a_color');
  const locSeed = gl.getAttribLocation(program, 'a_seed');
  gl.enableVertexAttribArray(locHome);
  gl.vertexAttribPointer(locHome, 2, gl.FLOAT, false, stride, 0);
  gl.enableVertexAttribArray(locColor);
  gl.vertexAttribPointer(locColor, 3, gl.FLOAT, false, stride, 2 * 4);
  gl.enableVertexAttribArray(locSeed);
  gl.vertexAttribPointer(locSeed, 4, gl.FLOAT, false, stride, 5 * 4);

  const uRes = gl.getUniformLocation(program, 'u_res');
  const uDpr = gl.getUniformLocation(program, 'u_dpr');
  const uIn = gl.getUniformLocation(program, 'u_in');
  const uOut = gl.getUniformLocation(program, 'u_out');
  const uTime = gl.getUniformLocation(program, 'u_time');
  const uSpread = gl.getUniformLocation(program, 'u_spread');
  const uSwirl = gl.getUniformLocation(program, 'u_swirl');

  const dpr = Math.min(window.devicePixelRatio || 1, 1.5);
  let w = window.innerWidth;
  let h = window.innerHeight;
  const syncSize = () => {
    w = Math.max(1, window.innerWidth);
    h = Math.max(1, window.innerHeight);
    canvas.width = Math.floor(w * dpr);
    canvas.height = Math.floor(h * dpr);
    gl.viewport(0, 0, canvas.width, canvas.height);
  };
  syncSize();
  window.addEventListener('resize', syncSize, { passive: true });

  // Timing beats (total ~1.48s):
  // 0.00 -> 0.62s : Sandstorm swirl gathers into MTE folded-ribbon "M"
  // 0.62 -> 0.86s : Crisp hold (mark breathes briefly)
  // 0.86 -> 1.48s : Sandstorm gust disperses outward + backdrop dissolves + Hero glides in!
  const GATHER_END = 0.62;
  const HOLD_END = 0.86;
  const TOTAL_END = 1.48;
  const t0 = performance.now();
  let heroTriggered = false;

  const caption = splash.querySelector('.splash-caption');

  function frame(now) {
    const t = (now - t0) * 0.001;
    const pIn = Math.min(1, t / GATHER_END);
    const pOut = t <= HOLD_END ? 0 : Math.min(1, (t - HOLD_END) / (TOTAL_END - HOLD_END));

    if (caption) {
      if (t > 0.34 && t < HOLD_END + 0.08) {
        caption.classList.add('is-visible');
      } else if (t >= HOLD_END + 0.08) {
        caption.classList.remove('is-visible');
      }
    }

    if (!heroTriggered && t >= HOLD_END) {
      heroTriggered = true;
      splash.classList.add('is-leaving');
      document.documentElement.classList.add('intro-done');
    }

    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);
    gl.uniform2f(uRes, w, h);
    gl.uniform1f(uDpr, dpr);
    gl.uniform1f(uIn, pIn);
    gl.uniform1f(uOut, pOut);
    gl.uniform1f(uTime, t);
    gl.uniform1f(uSpread, Math.min(540, Math.max(300, Math.min(w, h) * 0.52)));
    gl.uniform1f(uSwirl, 200.0);

    gl.drawArrays(gl.POINTS, 0, count);

    if (t < TOTAL_END) {
      requestAnimationFrame(frame);
    } else {
      window.removeEventListener('resize', syncSize);
      gl.getExtension('WEBGL_lose_context')?.loseContext();
      splash.remove();
    }
  }

  requestAnimationFrame(frame);
}
