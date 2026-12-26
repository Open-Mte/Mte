// MTE Download Page — Dramatic Original Single-Surface WebGL Shader
// "Hyper-Refractive Prismatic Vortex & Volumetric Aurora Rays"
// Built exclusively for the Download page (zero fBM or ribbon reuse from homepage):
// - 3D-warped polar optical rings with vivid chromatic RGB dispersion
// - Pointer-bending volumetric radial light shafts (god-rays)
// - Multi-depth drifting luminous dust / starlight particles
// - Vivid expanding chromatic shockwave on OS / architecture switch

const VERT_SRC = `
attribute vec2 a_pos;
varying vec2 v_uv;
void main() {
  v_uv = a_pos * 0.5 + 0.5;
  gl_Position = vec4(a_pos, 0.0, 1.0);
}
`;

const DOWNLOAD_VORTEX_FRAG_SRC = `
precision highp float;

varying vec2 v_uv;
uniform vec2 u_res;
uniform float u_time;
uniform vec2 u_mouse;
uniform float u_theme;
uniform float u_scroll;
uniform float u_pulse;
uniform vec3 u_accentA;
uniform vec3 u_accentB;
uniform vec3 u_accentC;

const float PI = 3.14159265359;

float hash21(vec2 p) {
  p = fract(p * vec2(234.34, 435.345));
  p += dot(p, p + 34.23);
  return fract(p.x * p.y);
}

// Analytical prismatic eclipse corona: dramatic sweeping rings framing a calm legible center
float lensField(vec2 p, float t, float chromaOff) {
  float r = length(p) + 0.001;
  float a = atan(p.y, p.x);

  float warp =
    0.15 * sin(a * 2.0 - t * 0.65 + r * 3.0 + chromaOff) +
    0.08 * cos(a * 3.0 + t * 0.48 - r * 4.2 - chromaOff * 1.4) +
    0.045 * sin(a * 5.0 - t * 0.85 + r * 2.1);

  float rw = r + warp;

  // Dramatic outer orbital rings & razor-bright caustic filaments framing the center
  float ring1 = exp(-pow((rw - 0.56) / 0.11, 2.0));
  float ring2 = exp(-pow((rw - 0.88) / 0.17, 2.0)) * 0.82;
  float filament = exp(-pow((rw - (0.60 + 0.055 * sin(t * 0.7 + a))) / 0.017, 2.0));

  float crescent = pow(clamp(0.56 + 0.44 * sin(a - t * 0.42 + chromaOff * 2.0), 0.0, 1.0), 1.5);
  float counterArc = pow(clamp(0.5 + 0.5 * cos(a * 2.0 + t * 0.35 - r * 2.4), 0.0, 1.0), 2.2);

  return ring1 * (0.65 + 0.95 * crescent) + ring2 * (0.5 + 0.85 * counterArc) + filament * 1.05 * (0.45 + 0.85 * crescent);
}

// Crisp volumetric light shafts radiating outward beyond the eclipse center
float godRays(vec2 p, float t) {
  float r = length(p) + 0.001;
  float a = atan(p.y, p.x);
  float ray1 = pow(clamp(0.5 + 0.5 * sin(a * 4.0 + t * 0.38 + sin(r * 2.4 - t * 0.5) * 0.55), 0.0, 1.0), 3.0);
  float ray2 = pow(clamp(0.5 + 0.5 * cos(a * 6.0 - t * 0.28 + r * 1.5), 0.0, 1.0), 3.8);
  float radialEnv = smoothstep(0.26, 0.62, r) * exp(-max(r - 0.35, 0.0) * 1.15);
  return (ray1 * 0.85 + ray2 * 0.6) * radialEnv;
}

// Layered floating micro-embers / stardust
float starLayer(vec2 p, float scale, float t) {
  vec2 gv = p * scale + vec2(0.0, -t * 0.25);
  vec2 id = floor(gv);
  vec2 f = fract(gv) - 0.5;
  float h = hash21(id);
  if (h < 0.78) return 0.0;
  vec2 off = (vec2(fract(h * 19.3), fract(h * 43.7)) - 0.5) * 0.62;
  float d = length(f - off);
  float twinkle = 0.55 + 0.45 * sin(t * (2.2 + h * 3.0) + h * 40.0);
  float core = smoothstep(0.065, 0.0, d);
  return core * twinkle * smoothstep(0.78, 1.0, h);
}

void main() {
  vec2 uv = v_uv;
  float aspect = u_res.x / max(u_res.y, 1.0);
  // Center the dramatic optical core slightly behind the headline & download CTA
  vec2 center = vec2(0.5, 0.54);
  vec2 p = (uv - center) * vec2(aspect, 1.0);
  vec2 m = (u_mouse - center) * vec2(aspect, 1.0);

  float t = u_time * 0.62;
  vec2 dm = p - m;
  float md2 = dot(dm, dm);
  float pointerHalo = exp(-md2 * 2.8);

  // Subtle magnetic camera parallax toward pointer + scroll drift
  vec2 parallax = m * -0.075 + vec2(0.0, u_scroll * 0.18);
  vec2 q = p + parallax;

  // Anamorphic widescreen stretch so orbital rings sweep dramatically across viewport
  vec2 qa = q * vec2(0.76, 1.08);

  // Chromatic dispersion across R / G / B channels for glass-prism drama
  float fR = lensField(qa, t,  0.11);
  float fG = lensField(qa, t,  0.00);
  float fB = lensField(qa, t, -0.11);

  // Volumetric rays + calm eclipse sanctuary behind center typography so text stays 100% legible
  float rays = godRays(qa, t);
  float textZoneDist = length((uv - vec2(0.5, 0.5)) * vec2(aspect * 0.88, 1.28));
  float centerSanctuary = smoothstep(0.24, 0.72, textZoneDist);

  // Vivid interactive OS-switch chromatic shockwave ring (u_pulse: 0 -> 1)
  float shockR = 0.0;
  float shockG = 0.0;
  float shockB = 0.0;
  if (u_pulse > 0.001 && u_pulse < 0.999) {
    float ease = 1.0 - pow(1.0 - u_pulse, 2.4);
    float rad = 0.28 + ease * 1.35;
    float fade = pow(1.0 - u_pulse, 1.5);
    float dist = length(qa);
    shockR = exp(-pow((dist - (rad + 0.022)) / 0.048, 2.0)) * fade;
    shockG = exp(-pow((dist - rad) / 0.045, 2.0)) * fade;
    shockB = exp(-pow((dist - (rad - 0.022)) / 0.048, 2.0)) * fade;
  }

  // Luminous drifting embers concentrated in the dramatic outer corona
  float stars = starLayer(q, 11.0, t * 0.7) * 0.85 + starLayer(q + vec2(3.1, 1.7), 19.0, t * 1.1) * 0.5;
  float starMask = smoothstep(1.35, 0.25, length(qa)) * (0.22 + 0.78 * centerSanctuary);

  // Compose rich jewel-toned chromatic corona (no white blowout in Dark mode)
  vec3 prismDark =
    u_accentA * (fG * 0.52 + rays * 0.44) +
    u_accentB * (fB * 0.44 + rays * 0.28 + pointerHalo * 0.14 * centerSanctuary) +
    u_accentC * (fR * 0.42 + pow(clamp(fR * fB, 0.0, 2.0), 1.4) * 0.22);

  // Controlled specular caustic crest (luminous without washing out to white)
  float hotCrest = pow(clamp((fR + fG + fB) * 0.22, 0.0, 1.0), 3.2);
  prismDark += mix(u_accentB, vec3(0.7, 0.9, 1.0), 0.45) * hotCrest * 0.26;

  // Shockwave burst
  vec3 shockCol = u_accentC * shockR * 0.52 + u_accentB * shockG * 0.62 + u_accentA * shockB * 0.52;
  shockCol += vec3(0.75, 0.92, 1.0) * shockG * 0.2;

  // Soft filmic compression keeps dark-mode highlights rich and readable (never blinding white)
  vec3 rawGlow = (prismDark + shockCol) * (0.1 + 0.9 * centerSanctuary);
  vec3 mappedGlow = rawGlow / (1.0 + rawGlow * 1.25);

  // Night composition: deep #090b10 base + rich saturated corona
  vec3 nightBg = vec3(0.0353, 0.0431, 0.0627);
  vec3 nightCol = nightBg + mappedGlow * 0.92;
  nightCol += mix(u_accentB, vec3(0.92, 0.96, 1.0), 0.45) * stars * starMask * 0.68;

  // Day composition: crisp #f8fafc behind text, dramatic holographic crystal corona around it
  vec3 dayBg = vec3(0.9725, 0.9804, 0.9882);
  float dayIntensity = clamp(((fR + fG + fB) * 0.26 + rays * 0.38 + pointerHalo * 0.14) * (0.12 + 0.88 * centerSanctuary), 0.0, 0.82);
  vec3 dayTint = mix(u_accentA, u_accentB, clamp(uv.x * 0.8 + 0.1, 0.0, 1.0));
  dayTint = mix(dayTint, u_accentC, clamp(fR * 0.46, 0.0, 0.58));
  vec3 dayCol = mix(dayBg, mix(vec3(1.0), dayTint, 0.48), dayIntensity);
  dayCol = mix(dayCol, mix(vec3(1.0), u_accentB, 0.58), clamp((hotCrest * 0.36 + (shockR + shockG + shockB) * 0.24) * (0.18 + 0.82 * centerSanctuary), 0.0, 0.65));
  dayCol = mix(dayCol, u_accentA, stars * starMask * 0.25);

  vec3 col = mix(dayCol, nightCol, u_theme);
  vec3 pageBg = mix(dayBg, nightBg, u_theme);

  // Seamless fade into page background at bottom and cleanly under the top navbar
  float bottomFade = smoothstep(0.0, 0.25, uv.y);
  float topNavEase = smoothstep(0.97, 0.72, uv.y);
  col = mix(pageBg, col, bottomFade * topNavEase);

  gl_FragColor = vec4(col, 1.0);
}
`;

// Dramatic tri-color prismatic palettes per OS
const OS_PALETTES = {
  mac: {
    a: [0.06, 0.42, 1.0],    // Electric Cobalt
    b: [0.02, 0.82, 1.0],    // Neon Cerulean
    c: [0.46, 0.28, 1.0],    // Prism Violet
  },
  win: {
    a: [0.18, 0.46, 1.0],    // Hyper Azure
    b: [0.36, 0.78, 1.0],    // Crystal Cyan
    c: [0.34, 0.32, 0.98],   // Deep Indigo
  },
  linux: {
    a: [0.02, 0.62, 0.86],   // Abyssal Cyan
    b: [0.06, 0.92, 0.68],   // Aurora Mint
    c: [0.16, 0.44, 0.98],   // Electric Blue
  },
};

class DownloadVortexShader {
  constructor(canvas, options = {}) {
    this.canvas = canvas;
    this.gl = null;
    this.program = null;
    this.uniforms = {};
    this.rafId = 0;
    this.visible = true;
    this.startTime = performance.now();
    this.mouse = { x: 0.5, y: 0.54, tx: 0.5, ty: 0.54 };
    this.themeVal = options.initialTheme ?? 0;
    this.themeTarget = this.themeVal;
    this.scrollVal = 0;
    this.scrollTarget = 0;
    this.pulseStart = -9999;
    const initPal = OS_PALETTES[options.initialOS] || OS_PALETTES.mac;
    this.accentA = [...initPal.a];
    this.accentATarget = [...initPal.a];
    this.accentB = [...initPal.b];
    this.accentBTarget = [...initPal.b];
    this.accentC = [...initPal.c];
    this.accentCTarget = [...initPal.c];
    this.reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    this.boundRender = this.render.bind(this);
    this.init();
  }

  init() {
    if (!this.canvas) return;
    const gl = this.canvas.getContext('webgl', {
      alpha: false,
      antialias: false,
      depth: false,
      stencil: false,
      powerPreference: 'high-performance',
      preserveDrawingBuffer: true,
    });
    if (!gl) {
      this.canvas.classList.add('shader-fallback');
      return;
    }
    this.gl = gl;

    const vs = this.compile(gl.VERTEX_SHADER, VERT_SRC);
    const fs = this.compile(gl.FRAGMENT_SHADER, DOWNLOAD_VORTEX_FRAG_SRC);
    if (!vs || !fs) {
      this.canvas.classList.add('shader-fallback');
      return;
    }

    const program = gl.createProgram();
    gl.attachShader(program, vs);
    gl.attachShader(program, fs);
    gl.linkProgram(program);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
      this.canvas.classList.add('shader-fallback');
      return;
    }
    this.program = program;
    gl.useProgram(program);

    const buf = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(
      gl.ARRAY_BUFFER,
      new Float32Array([-1, -1, 1, -1, -1, 1, -1, 1, 1, -1, 1, 1]),
      gl.STATIC_DRAW
    );

    const posLoc = gl.getAttribLocation(program, 'a_pos');
    gl.enableVertexAttribArray(posLoc);
    gl.vertexAttribPointer(posLoc, 2, gl.FLOAT, false, 0, 0);

    this.uniforms = {
      res: gl.getUniformLocation(program, 'u_res'),
      time: gl.getUniformLocation(program, 'u_time'),
      mouse: gl.getUniformLocation(program, 'u_mouse'),
      theme: gl.getUniformLocation(program, 'u_theme'),
      scroll: gl.getUniformLocation(program, 'u_scroll'),
      pulse: gl.getUniformLocation(program, 'u_pulse'),
      accentA: gl.getUniformLocation(program, 'u_accentA'),
      accentB: gl.getUniformLocation(program, 'u_accentB'),
      accentC: gl.getUniformLocation(program, 'u_accentC'),
    };

    this.resize();
    this.bindEvents();
    this.canvas.dataset.shaderReady = 'true';

    if (this.reducedMotion) {
      this.drawFrame(1.8, performance.now());
    } else {
      this.rafId = requestAnimationFrame(this.boundRender);
    }
  }

  compile(type, source) {
    const { gl } = this;
    const shader = gl.createShader(type);
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
      gl.deleteShader(shader);
      return null;
    }
    return shader;
  }

  resize() {
    if (!this.gl || !this.canvas) return;
    const rect = this.canvas.getBoundingClientRect();
    const scale = Math.min(window.devicePixelRatio || 1, 1.25);
    const w = Math.max(2, Math.floor(rect.width * scale));
    const h = Math.max(2, Math.floor(rect.height * scale));
    if (this.canvas.width !== w || this.canvas.height !== h) {
      this.canvas.width = w;
      this.canvas.height = h;
      this.gl.viewport(0, 0, w, h);
      const now = performance.now();
      this.drawFrame(this.reducedMotion ? 1.8 : (now - this.startTime) * 0.001, now);
    }
  }

  bindEvents() {
    this.resizeObserver = new ResizeObserver(() => this.resize());
    this.resizeObserver.observe(this.canvas);

    this.intersectionObserver = new IntersectionObserver(
      (entries) => {
        const entry = entries[0];
        this.visible = Boolean(entry && entry.isIntersecting);
        if (this.visible && !this.reducedMotion && !this.rafId) {
          this.rafId = requestAnimationFrame(this.boundRender);
        }
      },
      { threshold: 0.01 }
    );
    this.intersectionObserver.observe(this.canvas);

    window.addEventListener(
      'pointermove',
      (e) => {
        if (!this.visible) return;
        const rect = this.canvas.getBoundingClientRect();
        if (rect.width <= 0 || rect.height <= 0) return;
        this.mouse.tx = Math.min(1.15, Math.max(-0.15, (e.clientX - rect.left) / rect.width));
        this.mouse.ty = Math.min(1.15, Math.max(-0.15, 1.0 - (e.clientY - rect.top) / rect.height));
      },
      { passive: true }
    );

    window.addEventListener(
      'scroll',
      () => {
        if (!this.visible) return;
        this.scrollTarget = Math.min(2.0, (window.scrollY || 0) / Math.max(window.innerHeight, 1));
      },
      { passive: true }
    );
  }

  setTheme(isNight) {
    this.themeTarget = isNight ? 1.0 : 0.0;
    if (this.reducedMotion) {
      this.themeVal = this.themeTarget;
      this.drawFrame(1.8, performance.now());
    }
  }

  setOS(osKey, pulse = false) {
    const pal = OS_PALETTES[osKey] || OS_PALETTES.mac;
    this.accentATarget = [...pal.a];
    this.accentBTarget = [...pal.b];
    this.accentCTarget = [...pal.c];
    if (pulse && !this.reducedMotion) {
      this.pulseStart = performance.now();
    }
    if (this.reducedMotion) {
      this.accentA = [...pal.a];
      this.accentB = [...pal.b];
      this.accentC = [...pal.c];
      this.drawFrame(1.8, performance.now());
    }
  }

  triggerPulse() {
    if (!this.reducedMotion) {
      this.pulseStart = performance.now();
    }
  }

  drawFrame(elapsedSeconds, nowMs) {
    const { gl, program, uniforms } = this;
    if (!gl || !program) return;

    this.mouse.x += (this.mouse.tx - this.mouse.x) * 0.08;
    this.mouse.y += (this.mouse.ty - this.mouse.y) * 0.08;
    this.themeVal += (this.themeTarget - this.themeVal) * 0.1;
    this.scrollVal += (this.scrollTarget - this.scrollVal) * 0.1;
    for (let i = 0; i < 3; i++) {
      this.accentA[i] += (this.accentATarget[i] - this.accentA[i]) * 0.08;
      this.accentB[i] += (this.accentBTarget[i] - this.accentB[i]) * 0.08;
      this.accentC[i] += (this.accentCTarget[i] - this.accentC[i]) * 0.08;
    }

    const pulseElapsed = (nowMs - this.pulseStart) / 960;
    const pulse = pulseElapsed >= 0 && pulseElapsed <= 1 ? pulseElapsed : 0;

    gl.useProgram(program);
    if (uniforms.res) gl.uniform2f(uniforms.res, this.canvas.width, this.canvas.height);
    if (uniforms.time) gl.uniform1f(uniforms.time, elapsedSeconds);
    if (uniforms.mouse) gl.uniform2f(uniforms.mouse, this.mouse.x, this.mouse.y);
    if (uniforms.theme) gl.uniform1f(uniforms.theme, this.themeVal);
    if (uniforms.scroll) gl.uniform1f(uniforms.scroll, this.scrollVal);
    if (uniforms.pulse) gl.uniform1f(uniforms.pulse, pulse);
    if (uniforms.accentA) gl.uniform3f(uniforms.accentA, this.accentA[0], this.accentA[1], this.accentA[2]);
    if (uniforms.accentB) gl.uniform3f(uniforms.accentB, this.accentB[0], this.accentB[1], this.accentB[2]);
    if (uniforms.accentC) gl.uniform3f(uniforms.accentC, this.accentC[0], this.accentC[1], this.accentC[2]);

    gl.drawArrays(gl.TRIANGLES, 0, 6);
  }

  render(now) {
    if (!this.visible || document.hidden) {
      this.rafId = 0;
      return;
    }
    this.drawFrame((now - this.startTime) * 0.001, now);
    this.rafId = requestAnimationFrame(this.boundRender);
  }
}

export function initDownloadShaders(isNightInitial, initialOS = 'mac') {
  const heroCanvas = document.getElementById('dl-hero-shader');
  const surface = heroCanvas
    ? new DownloadVortexShader(heroCanvas, {
        initialTheme: isNightInitial ? 1.0 : 0.0,
        initialOS,
      })
    : null;

  return {
    setTheme(isNight) {
      if (surface) surface.setTheme(isNight);
    },
    setOS(osKey, pulse = false) {
      if (surface) surface.setOS(osKey, pulse);
    },
    triggerPulse() {
      if (surface) surface.triggerPulse();
    },
  };
}
