// MTE Official Website — Priority HTML-in-Canvas + Flicker-Free WebGL1 Fallback
// Architecture:
//   - 100% native browser window scrollbar in BOTH modes (never locks html/body overflow)
//   - Top Hero section (<section class="hero">) stays completely OUTSIDE ParticleScroll
//     so #hero-shader and the interactive MTE Workbench run natively at 60fps with zero particles
//   - Mode 1 (Priority): Native HTML-in-Canvas + WebGL2 (DavidHDev/canvas-ui ParticleScrollVanilla.ts,
//     Sandstorm preset) mounted in a sticky viewport wrapping ONLY post-Hero sections
//   - Mode 2 (Fallback): Universal WebGL1 pixel-sampled Sandstorm particles + pure GPU opacity crossfade
//     (zero CSS mask-image layer-promotion flicker, zero rebuild state flash)

const DEFAULTS = {
  point: 0.68,
  band: 420,
  density: 2.5,
  size: 1.3,
  spread: 220,
  gravity: 0.35,
  drift: 0.7,
  swirl: 60,
  stagger: 0.7,
  fade: 0.85,
  settle: 1.15,
  smoothing: 0.55,
};

const SANDSTORM_PRESET = {
  spread: 600,
  swirl: 220,
  drift: 1,
  gravity: 0.1,
};

const HASH = `
float hash (vec2 p) {
  return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453123);
}`;

const QUAD_VERT = `#version 300 es
precision highp float;
layout(location = 0) in vec2 aPos;
out vec2 vUv;
void main () {
  vUv = aPos * 0.5 + 0.5;
  gl_Position = vec4(aPos, 0.0, 1.0);
}`;

const BASE_FRAG = `#version 300 es
precision highp float;
in vec2 vUv;
out vec4 outColor;
uniform sampler2D uContent;
uniform sampler2D uRowTex;
uniform vec2 uRes;
uniform float uDensity;
uniform float uRowCount;
uniform float uStagger;
uniform float uMaxX;
uniform float uCover;
uniform float uScroll;
uniform float uWinStart;
uniform vec3 uBg;
${HASH}
void main () {
  vec2 px = vec2(vUv.x, 1.0 - vUv.y) * uRes;
  vec2 cell = floor(vec2(px.x, px.y + uScroll) / uDensity);
  float h1 = hash(cell);
  float d = h1 * uStagger;
  int row = int(clamp(cell.y - uWinStart, 0.0, uRowCount - 1.0));
  float p = texelFetch(uRowTex, ivec2(row, 0), 0).r;
  float t = clamp((p - d) / max(1.0 - d, 1e-3), 0.0, 1.0);
  float vis = step(0.9995, t) * step(px.x, uMaxX * uRes.x);
  vec4 tex = texture(uContent, vec2(vUv.x, 1.0 - vUv.y));
  outColor = vec4(mix(uBg, tex.rgb, vis * tex.a), uCover);
}`;

const POINT_VERT = `#version 300 es
precision highp float;
uniform sampler2D uRowTex;
uniform vec2 uRes;
uniform vec2 uGrid;
uniform float uDensity;
uniform float uStagger;
uniform float uSpread;
uniform float uGravity;
uniform float uDrift;
uniform float uSwirl;
uniform float uTime;
uniform float uFade;
uniform float uSize;
uniform float uDpr;
uniform float uMaxX;
uniform float uLag;
uniform float uScroll;
uniform float uWinStart;
out vec2 vCenter;
out float vSize;
out float vAlpha;
out float vMerge;
${HASH}
void main () {
  float fid = float(gl_VertexID);
  vec2 local = vec2(mod(fid, uGrid.x), floor(fid / uGrid.x));
  vec2 cell = vec2(local.x, local.y + uWinStart);
  float h1 = hash(cell);
  float h2 = hash(cell + vec2(1.7, 9.1));
  float h3 = hash(cell + vec2(5.5, 2.9));
  float h4 = hash(cell + vec2(8.4, 4.2));
  float d = h1 * uStagger;
  vec2 home = vec2(
    (cell.x + 0.5) * uDensity,
    (cell.y + 0.5) * uDensity - uScroll
  );
  int row = int(clamp(local.y, 0.0, uGrid.y - 1.0));
  float p = texelFetch(uRowTex, ivec2(row, 0), 0).r;
  float t = clamp((p - d) / max(1.0 - d, 1e-3), 0.0, 1.0);
  float e = 1.0 - pow(1.0 - t, 3.0);
  float vis = (1.0 - step(0.9995, t))
    * step(home.x, uMaxX * uRes.x)
    * step(home.y, uRes.y)
    * step(-uDensity, home.y);
  if (vis < 0.5) {
    gl_Position = vec4(2.0, 2.0, 2.0, 1.0);
    gl_PointSize = 0.0;
    vCenter = vec2(0.0);
    vSize = 0.0;
    vAlpha = 0.0;
    vMerge = 0.0;
    return;
  }
  vec2 dir = normalize(vec2(h2 - 0.5, h3 - 0.5) + vec2(1e-4, 0.0));
  float reach = 0.08 + 0.92 * pow(h4, 2.4);
  vec2 off = dir * uSpread * reach;
  off.y += uGravity * uSpread * (0.25 + 0.75 * h4);
  vec2 scat = home + off;
  vec2 pos = mix(scat, home, e);
  vec2 perp = vec2(-dir.y, dir.x);
  pos += perp * (h2 - 0.5) * 2.0 * uSwirl * sin(e * 3.14159);
  float tt = uTime * uDrift;
  float amp = (1.0 - e) * (uSpread * 0.05 + 2.5);
  pos += vec2(
    sin(tt * (4.0 + 5.0 * h2) + h3 * 40.0),
    cos(tt * (3.5 + 5.5 * h3) + h2 * 40.0)
  ) * amp;
  pos.y += uLag * (1.0 - e) * (0.5 + 0.5 * h4);
  pos += vec2(h4 - 0.5, h1 - 0.5) * uDensity * 3.0
    * (1.0 - smoothstep(0.5, 0.85, t));
  float grow = smoothstep(0.55, 1.0, e);
  float sizeCss = mix(uSize, uDensity * 1.3, grow);
  vCenter = home;
  vSize = sizeCss;
  vAlpha = mix(uFade, 1.0, e);
  vMerge = smoothstep(0.75, 0.97, t);
  gl_Position = vec4(
    pos.x / uRes.x * 2.0 - 1.0,
    1.0 - pos.y / uRes.y * 2.0,
    0.0,
    1.0
  );
  gl_PointSize = max(sizeCss * uDpr, 1.0);
}`;

const POINT_FRAG = `#version 300 es
precision highp float;
uniform sampler2D uContent;
uniform vec2 uRes;
in vec2 vCenter;
in float vSize;
in float vAlpha;
in float vMerge;
out vec4 outColor;
void main () {
  vec2 o = gl_PointCoord - 0.5;
  vec2 uv = clamp((vCenter + o * vSize) / uRes, 0.0, 1.0);
  vec4 tex = texture(uContent, uv);
  float circle = 1.0 - smoothstep(0.25, 0.5, length(o));
  float mask = mix(circle, 1.0, vMerge);
  float a = vAlpha * mask * tex.a;
  if (a < 0.01) discard;
  outColor = vec4(tex.rgb, a);
}`;

const canvasDimensionLimits = new WeakMap();

function getMaxCanvasDimension(context) {
  if (!context) return 16384;
  let limit = canvasDimensionLimits.get(context);
  if (limit === undefined) {
    limit = Math.min(
      context.getParameter(context.MAX_TEXTURE_SIZE),
      context.getParameter(context.MAX_RENDERBUFFER_SIZE),
    );
    canvasDimensionLimits.set(context, limit);
  }
  return limit;
}

function getNativeCanvasSize(element, context, deviceBoxes) {
  const box = deviceBoxes?.get(element);
  const scale = window.visualViewport?.scale || 1;
  const dpr = (window.devicePixelRatio || 1) * scale;
  let width = box ? Math.round(box.width * scale) : Math.round(Math.max(element.clientWidth, 1) * dpr);
  let height = box ? Math.round(box.height * scale) : Math.round(Math.max(element.clientHeight, 1) * dpr);
  width = Math.max(1, width);
  height = Math.max(1, height);

  const maxDimension = getMaxCanvasDimension(context);
  const longest = Math.max(width, height);
  if (longest > maxDimension) {
    const ratio = maxDimension / longest;
    width = Math.max(1, Math.floor(width * ratio));
    height = Math.max(1, Math.floor(height * ratio));
  }
  return { width, height };
}

function createCanvasResizeObserver(onResize) {
  const viewport = window.visualViewport;
  const deviceBoxes = new WeakMap();
  let frame = 0;
  let disconnected = false;
  let dprMedia = null;

  const schedule = () => {
    if (frame || disconnected) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      onResize();
    });
  };

  function watchDpr() {
    if (disconnected || typeof window.matchMedia !== 'function') return;
    if (dprMedia) {
      dprMedia.removeEventListener('change', onDprChange);
      dprMedia = null;
    }
    dprMedia = window.matchMedia(`(resolution: ${window.devicePixelRatio || 1}dppx)`);
    dprMedia.addEventListener('change', onDprChange, { once: true });
  }

  function onDprChange() {
    if (disconnected) return;
    watchDpr();
    schedule();
  }

  const observer = new ResizeObserver((entries) => {
    for (const entry of entries) {
      const dpBox = entry.devicePixelContentBoxSize?.[0];
      if (dpBox && dpBox.inlineSize > 0 && dpBox.blockSize > 0) {
        deviceBoxes.set(entry.target, { width: dpBox.inlineSize, height: dpBox.blockSize });
      }
    }
    schedule();
  });

  window.addEventListener('resize', schedule, { passive: true });
  viewport?.addEventListener('resize', schedule, { passive: true });
  watchDpr();

  return {
    deviceBoxes,
    observe(element, options) {
      observer.observe(element, options);
    },
    observeDeviceBox(element) {
      try {
        observer.observe(element, { box: 'device-pixel-content-box' });
      } catch {
        observer.observe(element);
      }
    },
    disconnect() {
      disconnected = true;
      observer.disconnect();
      cancelAnimationFrame(frame);
      window.removeEventListener('resize', schedule);
      viewport?.removeEventListener('resize', schedule);
      if (dprMedia) {
        dprMedia.removeEventListener('change', onDprChange);
        dprMedia = null;
      }
    },
  };
}

function isHtmlInCanvasBlocked() {
  if (typeof navigator === 'undefined') return false;
  const platform = navigator.userAgentData?.platform;
  return platform === 'Android' || /Android/i.test(navigator.userAgent);
}

function prepareHtmlInCanvas(source, content) {
  if ('content' in source) {
    source.setAttribute('content', 'drawable');
    content.setAttribute('drawable', '');
  } else {
    source.setAttribute('layoutsubtree', '');
  }
}

function drawHtmlInCanvas(source, context, content) {
  const transform = context.drawElementImage(content, 0, 0);
  if (transform && typeof source.updateElementGeometry === 'function') {
    source.updateElementGeometry(content, { canvasTransform: transform });
  }
}

function compileShader(gl, type, source) {
  const shader = gl.createShader(type);
  gl.shaderSource(shader, source);
  gl.compileShader(shader);
  if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
    console.error('ParticleScroll shader error:', gl.getShaderInfoLog(shader));
    gl.deleteShader(shader);
    return null;
  }
  return shader;
}

function supportsHtmlInCanvas() {
  if (typeof document === 'undefined' || isHtmlInCanvasBlocked()) return false;
  const probe = document.createElement('canvas');
  const ctx = probe.getContext('2d');
  return Boolean(
    ctx &&
    typeof ctx.drawElementImage === 'function' &&
    typeof probe.requestPaint === 'function',
  );
}

// ============================================================================
// Mode 1 (Priority): Sticky Post-Hero HTML-in-Canvas + WebGL2 on Native Scroll
// ============================================================================
function createStickyHtmlInCanvas(elements, options = {}, callbacks = {}) {
  const config = { ...DEFAULTS, ...options };
  const { host, stage, source, content, flow, output } = elements;
  const onActivityChange = typeof callbacks.onActivityChange === 'function' ? callbacks.onActivityChange : null;

  const sourceCtx = source.getContext('2d');
  const htmlInCanvas = Boolean(
    !isHtmlInCanvasBlocked() &&
    source.contains(content) &&
    sourceCtx &&
    typeof sourceCtx.drawElementImage === 'function' &&
    typeof source.requestPaint === 'function',
  );
  if (!htmlInCanvas) return null;

  const gl = output.getContext('webgl2', {
    alpha: true,
    depth: false,
    stencil: false,
    antialias: false,
    premultipliedAlpha: false,
    powerPreference: 'high-performance',
  });
  if (!gl || gl.isContextLost()) return null;

  prepareHtmlInCanvas(source, content);

  let contentDirty = false;
  let wantUpload = true;
  let overlayActive = false;
  let wake = () => {};

  function setOverlayActive(active) {
    if (overlayActive === active) return;
    overlayActive = active;
    output.style.opacity = active ? '1' : '0';
    document.documentElement.classList.toggle('ps-scrolling', active);
    if (onActivityChange) onActivityChange(active);
  }
  output.style.opacity = '0';

  source.onpaint = () => {
    try {
      sourceCtx.reset();
      drawHtmlInCanvas(source, sourceCtx, content);
      if (wantUpload || overlayActive) {
        contentDirty = true;
        wantUpload = false;
        wake();
      }
    } catch {
      /* ignore transient paint errors */
    }
  };

  function link(vertText, fragText) {
    const vert = compileShader(gl, gl.VERTEX_SHADER, vertText);
    const frag = compileShader(gl, gl.FRAGMENT_SHADER, fragText);
    const program = gl.createProgram();
    gl.attachShader(program, vert);
    gl.attachShader(program, frag);
    gl.linkProgram(program);
    const uniforms = {};
    const count = gl.getProgramParameter(program, gl.ACTIVE_UNIFORMS);
    for (let i = 0; i < count; i++) {
      const info = gl.getActiveUniform(program, i);
      uniforms[info.name] = gl.getUniformLocation(program, info.name);
    }
    return { program, vert, frag, uniforms };
  }

  const base = link(QUAD_VERT, BASE_FRAG);
  const points = link(POINT_VERT, POINT_FRAG);

  const quadVao = gl.createVertexArray();
  gl.bindVertexArray(quadVao);
  const quad = gl.createBuffer();
  gl.bindBuffer(gl.ARRAY_BUFFER, quad);
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
  gl.enableVertexAttribArray(0);
  gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
  const pointVao = gl.createVertexArray();

  const contentTexture = gl.createTexture();
  let contentTexW = 0;
  let contentTexH = 0;
  gl.bindTexture(gl.TEXTURE_2D, contentTexture);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, 1, 1, 0, gl.RGBA, gl.UNSIGNED_BYTE, new Uint8Array([0, 0, 0, 0]));

  let contentMaxX = 1;
  let rowTexWidth = 0;

  const rowTex = gl.createTexture();
  gl.bindTexture(gl.TEXTURE_2D, rowTex);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
  let rowProgress = new Float32Array(0);
  let rowWindow = new Float32Array(0);
  let rowsAnimating = false;
  let rowsAssembled = true;

  let postTop = 0;
  let flowHeight = 1;
  let lastAppliedLocal = -1;

  function syncFlowMetrics() {
    const h = Math.max(1, flow.scrollHeight);
    flowHeight = h;
    if (host.style.minHeight !== `${h}px`) {
      host.style.minHeight = `${h}px`;
    }
    postTop = Math.max(0, host.getBoundingClientRect().top + (window.scrollY || 0));
  }

  function applyLocalScroll(sy) {
    const stageH = Math.max(1, output.clientHeight || window.innerHeight);
    const maxLocal = Math.max(0, flowHeight - stageH);
    const pxScale = Math.max(1, window.devicePixelRatio || 1);
    const local = Math.round(Math.max(0, Math.min(maxLocal, sy - postTop)) * pxScale) / pxScale;
    if (local !== lastAppliedLocal) {
      lastAppliedLocal = local;
      flow.style.transform = `translate3d(0, ${-local}px, 0)`;
    }
    return local;
  }

  let bg = [0.03, 0.035, 0.047];
  const bgProbe = document.createElement('canvas');
  bgProbe.width = bgProbe.height = 1;
  const bgCtx = bgProbe.getContext('2d', { willReadFrequently: true });

  function syncBgColor() {
    if (!bgCtx) return;
    let el = content;
    while (el) {
      const css = getComputedStyle(el).backgroundColor;
      if (css && css !== 'transparent') {
        bgCtx.clearRect(0, 0, 1, 1);
        bgCtx.fillStyle = css;
        bgCtx.fillRect(0, 0, 1, 1);
        const [r, g, b, a] = bgCtx.getImageData(0, 0, 1, 1).data;
        if (a > 0) {
          bg = [r / 255, g / 255, b / 255];
          return;
        }
      }
      el = el.parentElement;
    }
    bg = [0, 0, 0];
  }

  let observer = null;

  function syncCanvasSize() {
    syncFlowMetrics();
    const outSize = getNativeCanvasSize(output, gl, observer?.deviceBoxes);
    if (output.width !== outSize.width || output.height !== outSize.height) {
      output.width = outSize.width;
      output.height = outSize.height;
    }
    contentMaxX = Math.min(1, Math.max(0.05, content.clientWidth / Math.max(output.clientWidth, 1)));
    const srcSize = getNativeCanvasSize(source, gl, observer?.deviceBoxes);
    if (source.width !== srcSize.width || source.height !== srcSize.height) {
      source.width = srcSize.width;
      source.height = srcSize.height;
      contentTexW = 0;
      contentTexH = 0;
    }
    applyLocalScroll(window.scrollY || 0);
    wantUpload = true;
    source.requestPaint();
  }

  const motionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
  let reducedMotion = motionQuery.matches;

  let time = 0;
  let sySmooth = window.scrollY || 0;
  syncCanvasSize();
  syncBgColor();

  function uploadContent() {
    if (!contentDirty) return;
    contentDirty = false;
    gl.bindTexture(gl.TEXTURE_2D, contentTexture);
    if (contentTexW !== source.width || contentTexH !== source.height) {
      contentTexW = source.width;
      contentTexH = source.height;
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, source);
    } else {
      gl.texSubImage2D(gl.TEXTURE_2D, 0, 0, 0, gl.RGBA, gl.UNSIGNED_BYTE, source);
    }
  }

  function rowTargetFor(flowRowY) {
    if (reducedMotion) return 1;
    const h = Math.max(output.clientHeight || window.innerHeight, 1);
    const band = Math.max(config.band, 1);
    const maxSy = Math.max(0, postTop + flowHeight - h);
    let line = Math.min(Math.max(config.point, 0), 1) * h;
    if (maxSy <= postTop + 1) {
      line = h + band;
    } else {
      const endP = Math.min(Math.max((sySmooth - (maxSy - h * 0.5)) / (h * 0.5), 0), 1);
      line += (h + band - line) * endP * endP;
    }
    // Continuous screen-space Y across handoff from Hero into post-Hero stage
    const screenY = postTop + flowRowY - sySmooth;
    return Math.min(Math.max((line + band - screenY) / band, 0), 1);
  }

  function updateRows(dt, density, winStart, winLen) {
    const docRows = Math.max(1, Math.ceil(flowHeight / density));
    if (rowProgress.length !== docRows) {
      const next = new Float32Array(docRows);
      for (let i = 0; i < docRows; i++) {
        next[i] = rowTargetFor((i + 0.5) * density);
      }
      rowProgress = next;
    }
    if (rowWindow.length !== winLen) rowWindow = new Float32Array(winLen);
    rowsAnimating = false;
    let minP = 1;
    const settle = Math.max(config.settle, 0.05);
    for (let i = 0; i < docRows; i++) {
      const target = rowTargetFor((i + 0.5) * density);
      let p = rowProgress[i];
      const inWin = i >= winStart - 4 && i < winStart + winLen + 4;
      if (p !== target) {
        if (reducedMotion || !inWin) {
          p = target;
        } else {
          if (p < target) p = Math.min(p + dt / settle, target);
          else p = Math.max(p - dt / (settle * 0.6), target);
          if (p !== target) rowsAnimating = true;
        }
        rowProgress[i] = p;
      }
      if (inWin && p < minP) minP = p;
    }
    rowsAssembled = minP >= 0.9995;
    rowWindow.fill(1);
    const from = Math.min(Math.max(winStart, 0), docRows);
    const to = Math.min(winStart + winLen, docRows);
    if (to > from) {
      rowWindow.set(rowProgress.subarray(from, to), from - winStart);
    }
    gl.bindTexture(gl.TEXTURE_2D, rowTex);
    if (rowTexWidth !== winLen) {
      rowTexWidth = winLen;
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.R32F, winLen, 1, 0, gl.RED, gl.FLOAT, rowWindow);
    } else {
      gl.texSubImage2D(gl.TEXTURE_2D, 0, 0, 0, winLen, 1, gl.RED, gl.FLOAT, rowWindow);
    }
  }

  function render(dt, localScroll) {
    const w = Math.max(output.clientWidth, 1);
    const h = Math.max(output.clientHeight, 1);
    const dpr = output.width / w;
    const density = Math.max(Math.max(config.density, 1), Math.sqrt((w * h) / 480000));
    const gridX = Math.ceil(w / density);
    const winStart = Math.floor(localScroll / density);
    const winLen = Math.ceil(h / density) + 2;
    const stagger = Math.min(Math.max(config.stagger, 0), 0.95);
    updateRows(dt, density, winStart, winLen);

    const needsOverlay = !rowsAssembled || rowsAnimating;
    setOverlayActive(needsOverlay);
    if (!needsOverlay) return;

    uploadContent();

    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    gl.viewport(0, 0, output.width, output.height);
    gl.activeTexture(gl.TEXTURE1);
    gl.bindTexture(gl.TEXTURE_2D, rowTex);
    gl.activeTexture(gl.TEXTURE0);
    gl.bindTexture(gl.TEXTURE_2D, contentTexture);

    gl.disable(gl.BLEND);
    gl.useProgram(base.program);
    gl.bindVertexArray(quadVao);
    gl.uniform1i(base.uniforms.uContent, 0);
    gl.uniform1i(base.uniforms.uRowTex, 1);
    gl.uniform2f(base.uniforms.uRes, w, h);
    gl.uniform1f(base.uniforms.uDensity, density);
    gl.uniform1f(base.uniforms.uRowCount, winLen);
    gl.uniform1f(base.uniforms.uStagger, stagger);
    gl.uniform1f(base.uniforms.uMaxX, contentMaxX);
    gl.uniform1f(base.uniforms.uCover, 1);
    gl.uniform1f(base.uniforms.uScroll, localScroll);
    gl.uniform1f(base.uniforms.uWinStart, winStart);
    gl.uniform3f(base.uniforms.uBg, bg[0], bg[1], bg[2]);
    gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);

    if (rowsAssembled) return;

    let firstRow = winLen;
    let lastRow = -1;
    for (let r = 0; r < winLen; r++) {
      if (rowWindow[r] < 0.9995) {
        if (r < firstRow) firstRow = r;
        lastRow = r;
      }
    }
    if (lastRow < firstRow) return;

    gl.enable(gl.BLEND);
    gl.blendFuncSeparate(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA, gl.ZERO, gl.ONE);
    gl.useProgram(points.program);
    gl.bindVertexArray(pointVao);
    gl.uniform1i(points.uniforms.uRowTex, 1);
    gl.uniform2f(points.uniforms.uRes, w, h);
    gl.uniform2f(points.uniforms.uGrid, gridX, winLen);
    gl.uniform1f(points.uniforms.uDensity, density);
    gl.uniform1f(points.uniforms.uStagger, stagger);
    gl.uniform1f(points.uniforms.uSpread, Math.max(config.spread, 0));
    gl.uniform1f(points.uniforms.uGravity, Math.min(Math.max(config.gravity, -1), 1));
    gl.uniform1f(points.uniforms.uDrift, Math.max(config.drift, 0));
    gl.uniform1f(points.uniforms.uSwirl, Math.max(config.swirl, 0));
    gl.uniform1f(points.uniforms.uTime, time);
    gl.uniform1f(points.uniforms.uFade, Math.min(Math.max(config.fade, 0), 1));
    gl.uniform1f(points.uniforms.uSize, Math.max(config.size, 0.5));
    gl.uniform1f(points.uniforms.uDpr, dpr);
    gl.uniform1f(points.uniforms.uMaxX, contentMaxX);
    gl.uniform1i(points.uniforms.uContent, 0);
    gl.uniform1f(points.uniforms.uLag, lag);
    gl.uniform1f(points.uniforms.uScroll, localScroll);
    gl.uniform1f(points.uniforms.uWinStart, winStart);
    gl.drawArrays(gl.POINTS, firstRow * gridX, (lastRow - firstRow + 1) * gridX);
    gl.bindVertexArray(quadVao);
    gl.disable(gl.BLEND);
  }

  let raf = 0;
  let lastTime = performance.now();
  let destroyed = false;
  let running = false;
  let visible = true;
  let lag = 0;
  let lastSy = window.scrollY || 0;

  function frame(now) {
    if (destroyed) return;
    if (!visible) {
      running = false;
      return;
    }
    const delta = Math.min((now - lastTime) / 1000, 1 / 30);
    lastTime = now;
    time += delta;
    const sy = window.scrollY || 0;
    const localScroll = applyLocalScroll(sy);
    lag += sy - lastSy;
    lastSy = sy;
    lag *= Math.exp(-delta / 0.22);
    lag = Math.min(Math.max(lag, -400), 400);
    if (reducedMotion || Math.abs(lag) < 0.1) lag = 0;

    const tau = config.smoothing;
    const k = reducedMotion || tau <= 0 ? 1 : 1 - Math.exp(-delta / Math.max(tau, 1e-4));
    sySmooth += (sy - sySmooth) * k;
    if (Math.abs(sy - sySmooth) < 0.5) sySmooth = sy;

    render(delta, localScroll);
    if (!contentDirty && sySmooth === sy && !rowsAnimating && rowsAssembled && lag === 0) {
      setOverlayActive(false);
      running = false;
      return;
    }
    raf = requestAnimationFrame(frame);
  }

  function start() {
    if (destroyed || running || !visible) return;
    running = true;
    lastTime = performance.now();
    raf = requestAnimationFrame(frame);
  }

  wake = start;

  function onScroll() {
    const sy = window.scrollY || 0;
    applyLocalScroll(sy);
    wantUpload = true;
    source.requestPaint();
    start();
  }
  window.addEventListener('scroll', onScroll, { passive: true });

  // Route in-page anchor links targeting elements inside ps-flow cleanly on native window scroll
  function onAnchorClick(e) {
    const link = e.target?.closest?.('a[href^="#"]');
    if (!link) return;
    const href = link.getAttribute('href');
    if (!href || href === '#' || href === '#top') return;
    const target = document.querySelector(href);
    if (!target || !flow.contains(target)) return;
    e.preventDefault();
    syncFlowMetrics();
    const offsetInFlow = target.getBoundingClientRect().top - flow.getBoundingClientRect().top;
    window.scrollTo({ top: Math.max(0, postTop + offsetInFlow), behavior: 'smooth' });
  }
  document.addEventListener('click', onAnchorClick);

  function onMotionChange() {
    reducedMotion = motionQuery.matches;
    start();
  }
  motionQuery.addEventListener('change', onMotionChange);

  observer = createCanvasResizeObserver(() => {
    syncCanvasSize();
    start();
  });
  observer.observeDeviceBox(output);
  observer.observeDeviceBox(source);
  observer.observe(flow);

  let intersecting = true;
  function syncVisibility() {
    visible = intersecting && document.visibilityState !== 'hidden';
    if (visible) {
      start();
    } else if (running) {
      cancelAnimationFrame(raf);
      running = false;
    }
  }
  const intersection = new IntersectionObserver((entries) => {
    intersecting = entries[entries.length - 1]?.isIntersecting ?? true;
    syncVisibility();
  }, { rootMargin: '200px 0px' });
  document.addEventListener('visibilitychange', syncVisibility);
  intersection.observe(stage);

  return {
    requestPaint() {
      syncBgColor();
      syncFlowMetrics();
      applyLocalScroll(window.scrollY || 0);
      if (overlayActive) {
        wantUpload = true;
        start();
      }
      source.requestPaint();
    },
    destroy() {
      destroyed = true;
      cancelAnimationFrame(raf);
      setOverlayActive(false);
      window.removeEventListener('scroll', onScroll);
      document.removeEventListener('click', onAnchorClick);
      observer.disconnect();
      intersection.disconnect();
      document.removeEventListener('visibilitychange', syncVisibility);
      motionQuery.removeEventListener('change', onMotionChange);
      gl.deleteTexture(contentTexture);
      gl.deleteTexture(rowTex);
      gl.deleteProgram(base.program);
      gl.deleteProgram(points.program);
      gl.deleteShader(base.vert);
      gl.deleteShader(base.frag);
      gl.deleteShader(points.vert);
      gl.deleteShader(points.frag);
      gl.deleteBuffer(quad);
      gl.deleteVertexArray(quadVao);
      gl.deleteVertexArray(pointVao);
      source.onpaint = null;
    },
  };
}

// ============================================================================
// Mode 2 (Fallback): Universal WebGL1 Sandstorm + Pure GPU Opacity (Zero Flicker)
// ============================================================================
const FB_VERT = `
precision mediump float;
attribute vec2 a_home;
attribute vec4 a_color;

uniform sampler2D uRowTex;
uniform vec2 uRes;
uniform float uDensity;
uniform float uRowCount;
uniform float uRowStep;
uniform float uWinStart;
uniform float uStagger;
uniform float uSpread;
uniform float uGravity;
uniform float uDrift;
uniform float uSwirl;
uniform float uTime;
uniform float uFade;
uniform float uSize;
uniform float uDpr;
uniform float uLag;
uniform float uScroll;

varying float vAlpha;
varying float vMerge;
varying vec3 vColor;

${HASH}

void main() {
  vec2 home = vec2(a_home.x, a_home.y - uScroll);
  float cullPad = uSpread + uSwirl + 140.0;
  if (home.y < -cullPad || home.y > uRes.y + cullPad) {
    gl_Position = vec4(2.0, 2.0, 2.0, 1.0);
    gl_PointSize = 0.0;
    vAlpha = 0.0;
    vMerge = 0.0;
    vColor = vec3(0.0);
    return;
  }

  float localRow = floor(a_home.y / uRowStep) - uWinStart;
  float rowU = (clamp(localRow, 0.0, max(uRowCount - 1.0, 1.0)) + 0.5) / max(uRowCount, 1.0);
  float p = texture2D(uRowTex, vec2(rowU, 0.5)).r;

  vec2 cell = floor(a_home / uDensity);
  float h1 = hash(cell);
  float h2 = hash(cell + vec2(1.7, 9.1));
  float h3 = hash(cell + vec2(5.5, 2.9));
  float h4 = hash(cell + vec2(8.4, 4.2));

  float d = h1 * uStagger;
  float t = clamp((p - d) / max(1.0 - d, 0.001), 0.0, 1.0);
  float e = 1.0 - pow(1.0 - t, 3.0);

  if (t >= 0.88) {
    gl_Position = vec4(2.0, 2.0, 2.0, 1.0);
    gl_PointSize = 0.0;
    vAlpha = 0.0;
    vMerge = 0.0;
    vColor = vec3(0.0);
    return;
  }

  vec2 dir = normalize(vec2(h2 - 0.5, h3 - 0.5) + vec2(0.0001, 0.0));
  float reach = 0.08 + 0.92 * pow(h4, 2.4);
  vec2 off = dir * uSpread * reach;
  off.y += uGravity * uSpread * (0.25 + 0.75 * h4);

  vec2 scat = home + off;
  vec2 pos = mix(scat, home, e);

  vec2 perp = vec2(-dir.y, dir.x);
  pos += perp * (h2 - 0.5) * 2.0 * uSwirl * sin(e * 3.14159);

  float tt = uTime * uDrift;
  float calm = 1.0 - e;
  float amp = calm * calm * (uSpread * 0.028 + 1.0);
  pos += vec2(
    sin(tt * (1.2 + 1.6 * h2) + h3 * 40.0),
    cos(tt * (1.1 + 1.7 * h3) + h2 * 40.0)
  ) * amp;

  pos.y += uLag * calm * calm * (0.3 + 0.5 * h4);

  float grow = smoothstep(0.4, 0.85, e);
  float sizeCss = mix(uSize, uDensity * 1.05, grow);
  float landFade = 1.0 - smoothstep(0.56, 0.88, t);

  vAlpha = a_color.a * mix(uFade, 1.0, e) * landFade;
  vMerge = smoothstep(0.55, 0.84, t);
  vColor = a_color.rgb;

  gl_Position = vec4(pos.x / uRes.x * 2.0 - 1.0, 1.0 - pos.y / uRes.y * 2.0, 0.0, 1.0);
  gl_PointSize = max(sizeCss * uDpr, 1.0);
}
`;

const FB_FRAG = `
precision mediump float;
varying float vAlpha;
varying float vMerge;
varying vec3 vColor;
void main() {
  if (vAlpha <= 0.01) discard;
  vec2 o = gl_PointCoord - 0.5;
  float circle = 1.0 - smoothstep(0.26, 0.5, length(o));
  float mask = mix(circle, 1.0, vMerge);
  float a = vAlpha * mask;
  if (a < 0.01) discard;
  gl_FragColor = vec4(vColor, a);
}
`;

function parseAlpha(colorStr) {
  if (!colorStr || colorStr === 'transparent' || colorStr === 'none') return 0;
  const m = colorStr.match(/rgba?\(([^)]+)\)/);
  if (!m) return 1;
  const parts = m[1].split(/[\s,/]+/).filter(Boolean);
  if (parts.length < 4) return 1;
  const a = parseFloat(parts[3]);
  return Number.isFinite(a) ? a : 1;
}

function drawBoxShape(ctx, x, y, w, h, radius) {
  ctx.beginPath();
  if (radius > 0.5) {
    const r = Math.min(radius, w * 0.5, h * 0.5);
    ctx.moveTo(x + r, y);
    ctx.arcTo(x + w, y, x + w, y + h, r);
    ctx.arcTo(x + w, y + h, x, y + h, r);
    ctx.arcTo(x, y + h, x, y, r);
    ctx.arcTo(x, y, x + w, y, r);
    ctx.closePath();
  } else {
    ctx.rect(x, y, w, h);
  }
}

function computeBaselineY(ctx, txt, rect, baseTop, fontSize) {
  const m = ctx.measureText(txt);
  const ascent = m.fontBoundingBoxAscent || m.actualBoundingBoxAscent || fontSize * 0.82;
  const descent = m.fontBoundingBoxDescent || m.actualBoundingBoxDescent || fontSize * 0.2;
  const padTop = (rect.height - (ascent + descent)) * 0.5;
  return rect.top - baseTop + padTop + ascent;
}

function drawTextNode(ctx, node, parentCs, baseLeft, baseTop) {
  const raw = node.nodeValue;
  if (!raw || !raw.trim()) return;
  const fontSize = parseFloat(parentCs.fontSize) || 14;
  const fontStyle = parentCs.fontStyle && parentCs.fontStyle !== 'normal' ? `${parentCs.fontStyle} ` : '';
  ctx.font = `${fontStyle}${parentCs.fontWeight || '400'} ${fontSize}px ${parentCs.fontFamily || 'sans-serif'}`;
  ctx.fillStyle = parentCs.color || '#ffffff';
  ctx.textBaseline = 'alphabetic';
  ctx.textAlign = 'left';

  const range = document.createRange();
  range.selectNodeContents(node);
  const rects = range.getClientRects();
  if (!rects.length) return;

  const ws = parentCs.whiteSpace || 'normal';
  const preserveNewlines = ws === 'pre' || ws === 'pre-wrap' || ws === 'pre-line';

  if (rects.length === 1 && !preserveNewlines) {
    const r = rects[0];
    const txt = raw.replace(/\s+/g, ' ').trim();
    if (txt) ctx.fillText(txt, r.left - baseLeft, computeBaselineY(ctx, txt, r, baseTop, fontSize));
    return;
  }

  if (preserveNewlines) {
    let idx = 0;
    const lines = raw.split('\n');
    for (let li = 0; li < lines.length; li++) {
      const line = lines[li];
      const end = idx + line.length;
      if (line.length > 0) {
        range.setStart(node, idx);
        range.setEnd(node, end);
        const lr = range.getClientRects()[0];
        if (lr && lr.width > 0) ctx.fillText(line, lr.left - baseLeft, computeBaselineY(ctx, line, lr, baseTop, fontSize));
      }
      idx = end + 1;
    }
    return;
  }

  const len = raw.length;
  let pos = 0;
  while (pos < len) {
    while (pos < len && /\s/.test(raw[pos])) pos++;
    if (pos >= len) break;
    range.setStart(node, pos);
    range.setEnd(node, Math.min(len, pos + 1));
    const firstRect = range.getClientRects()[0];
    if (!firstRect) { pos++; continue; }
    const lineTop = firstRect.top;
    let lo = pos + 1;
    let hi = len;
    let best = pos + 1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      range.setStart(node, pos);
      range.setEnd(node, mid);
      const rs = range.getClientRects();
      if (rs.length <= 1 && (!rs[0] || Math.abs(rs[0].top - lineTop) < firstRect.height * 0.6)) {
        best = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    const slice = raw.slice(pos, best).replace(/\s+/g, ' ').trim();
    if (slice) {
      range.setStart(node, pos);
      range.setEnd(node, best);
      const lr = range.getClientRects()[0] || firstRect;
      ctx.fillText(slice, lr.left - baseLeft, computeBaselineY(ctx, slice, lr, baseTop, fontSize));
    }
    pos = Math.max(best, pos + 1);
  }
}

function drawInlineSvg(ctx, svgEl, baseLeft, baseTop) {
  const sr = svgEl.getBoundingClientRect();
  if (sr.width < 2 || sr.height < 2) return;
  const vb = (svgEl.getAttribute('viewBox') || '').trim().split(/[\s,]+/).map(Number);
  const vbW = vb.length === 4 && vb[2] > 0 ? vb[2] : sr.width;
  const vbH = vb.length === 4 && vb[3] > 0 ? vb[3] : sr.height;
  const scale = Math.min(sr.width / vbW, sr.height / vbH);
  ctx.save();
  ctx.translate(sr.left - baseLeft + (sr.width - vbW * scale) * 0.5, sr.top - baseTop + (sr.height - vbH * scale) * 0.5);
  ctx.scale(scale, scale);
  svgEl.querySelectorAll('path, circle, text').forEach((child) => {
    const cs = getComputedStyle(child);
    const tag = child.tagName.toLowerCase();
    const fill = cs.fill && cs.fill !== 'none' ? cs.fill : null;
    const stroke = cs.stroke && cs.stroke !== 'none' ? cs.stroke : null;
    if (tag === 'path') {
      const d = child.getAttribute('d');
      if (!d) return;
      const p2d = new Path2D(d);
      if (fill) { ctx.fillStyle = fill; ctx.fill(p2d); }
      if (stroke) { ctx.strokeStyle = stroke; ctx.lineWidth = parseFloat(cs.strokeWidth) || 1.6; ctx.stroke(p2d); }
    } else if (tag === 'circle') {
      ctx.beginPath();
      ctx.arc(parseFloat(child.getAttribute('cx')) || 0, parseFloat(child.getAttribute('cy')) || 0, parseFloat(child.getAttribute('r')) || 0, 0, Math.PI * 2);
      if (fill) { ctx.fillStyle = fill; ctx.fill(); }
    } else if (tag === 'text') {
      ctx.font = `500 ${parseFloat(child.getAttribute('font-size')) || 11}px ${cs.fontFamily || 'monospace'}`;
      ctx.fillStyle = fill || cs.color || '#ccc';
      ctx.textBaseline = 'alphabetic';
      ctx.fillText(child.textContent || '', parseFloat(child.getAttribute('x')) || 0, parseFloat(child.getAttribute('y')) || 0);
    }
  });
  ctx.restore();
}

function createWebGLFallback() {
  const canvas = document.createElement('canvas');
  canvas.className = 'ps-fallback-canvas';
  canvas.id = 'particle-scroll-canvas';
  canvas.setAttribute('aria-hidden', 'true');
  document.body.appendChild(canvas);

  const gl =
    canvas.getContext('webgl', { alpha: true, antialias: false, depth: false, stencil: false, premultipliedAlpha: false, powerPreference: 'high-performance' }) ||
    canvas.getContext('experimental-webgl', { alpha: true, depth: false });
  if (!gl) {
    canvas.remove();
    return null;
  }

  const vs = compileShader(gl, gl.VERTEX_SHADER, FB_VERT);
  const fs = compileShader(gl, gl.FRAGMENT_SHADER, FB_FRAG);
  if (!vs || !fs) { canvas.remove(); return null; }
  const program = gl.createProgram();
  gl.attachShader(program, vs);
  gl.attachShader(program, fs);
  gl.linkProgram(program);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) { canvas.remove(); return null; }

  const locHome = gl.getAttribLocation(program, 'a_home');
  const locColor = gl.getAttribLocation(program, 'a_color');
  const u = {
    rowTex: gl.getUniformLocation(program, 'uRowTex'),
    res: gl.getUniformLocation(program, 'uRes'),
    density: gl.getUniformLocation(program, 'uDensity'),
    rowCount: gl.getUniformLocation(program, 'uRowCount'),
    rowStep: gl.getUniformLocation(program, 'uRowStep'),
    winStart: gl.getUniformLocation(program, 'uWinStart'),
    stagger: gl.getUniformLocation(program, 'uStagger'),
    spread: gl.getUniformLocation(program, 'uSpread'),
    gravity: gl.getUniformLocation(program, 'uGravity'),
    drift: gl.getUniformLocation(program, 'uDrift'),
    swirl: gl.getUniformLocation(program, 'uSwirl'),
    time: gl.getUniformLocation(program, 'uTime'),
    fade: gl.getUniformLocation(program, 'uFade'),
    size: gl.getUniformLocation(program, 'uSize'),
    dpr: gl.getUniformLocation(program, 'uDpr'),
    lag: gl.getUniformLocation(program, 'uLag'),
    scroll: gl.getUniformLocation(program, 'uScroll'),
  };

  const posBuf = gl.createBuffer();
  const colBuf = gl.createBuffer();
  const rowTex = gl.createTexture();
  gl.bindTexture(gl.TEXTURE_2D, rowTex);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
  gl.enable(gl.BLEND);
  gl.blendFuncSeparate(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA, gl.ONE, gl.ONE_MINUS_SRC_ALPHA);

  const ROW_STEP = 4;
  const cfg = {
    ...DEFAULTS,
    ...SANDSTORM_PRESET,
    point: 0.84,
    band: 380,
    size: 1.35,
    spread: 560,
    swirl: 210,
    stagger: 0.72,
    fade: 0.88,
    settle: 1.05,
    smoothing: 0.48,
  };
  const offCanvas = document.createElement('canvas');
  const offCtx = offCanvas.getContext('2d', { willReadFrequently: true });

  // Only post-Hero sections enter the particle effect
  const TARGET_SELECTOR = '.section-head, .feat-spotlight, .feat-spec-item, .bench-kpis, .bench-window, .bench-spec-item, .theme-toolbar, .theme-option, #appearance-preview, .code-card, .abilities li, .dl-panel';
  let targets = [];
  document.documentElement.classList.add('has-particle-fallback');
  function syncTargets() {
    targets = Array.from(document.querySelectorAll(TARGET_SELECTOR)).filter((el) => !el.closest('.hero'));
    targets.forEach((el) => {
      if (el.classList.contains('ps-target')) return;
      el.classList.add('ps-target');
      if (el.getBoundingClientRect().top > (window.innerHeight || 900) * 0.86) {
        el.style.opacity = '0';
        el.style.pointerEvents = 'none';
      } else {
        el.style.opacity = '1';
      }
    });
  }
  syncTargets();

  let heroBottom = 0;
  function syncHeroBottom() {
    const heroEl = document.querySelector('.hero');
    heroBottom = heroEl ? Math.max(0, heroEl.getBoundingClientRect().bottom + (window.scrollY || 0)) : 0;
  }

  let viewW = 1;
  let viewH = 1;
  let dpr = 1;
  let activeStep = 2.5;
  let batches = [];
  let rowProgress = new Float32Array(0);
  let rowWindowBytes = new Uint8Array(0);
  let rowTexWidth = 0;
  let scrollSmooth = window.scrollY || 0;
  let lastScrollY = scrollSmooth;
  let lag = 0;
  let startTime = performance.now();
  let lastTime = startTime;
  let rafId = 0;
  let rebuildJobId = 0;
  let rebuildTid = 0;

  function resize() {
    dpr = Math.min(window.devicePixelRatio || 1, 1.5);
    const cr = canvas.getBoundingClientRect();
    viewW = Math.max(1, cr.width || document.documentElement.clientWidth || window.innerWidth);
    viewH = Math.max(1, cr.height || document.documentElement.clientHeight || window.innerHeight);
    const cw = Math.round(viewW * dpr);
    const ch = Math.round(viewH * dpr);
    if (canvas.width !== cw || canvas.height !== ch) {
      canvas.width = cw;
      canvas.height = ch;
      gl.viewport(0, 0, cw, ch);
    }
    syncHeroBottom();
  }

  function rasterizeTarget(el, step) {
    const rect = el.getBoundingClientRect();
    const w = Math.ceil(rect.width);
    const h = Math.ceil(rect.height);
    if (w < 24 || h < 16 || !offCtx) return null;
    if (offCanvas.width < w || offCanvas.height < h) {
      offCanvas.width = Math.max(offCanvas.width, w);
      offCanvas.height = Math.max(offCanvas.height, h);
    }
    offCtx.clearRect(0, 0, w, h);
    const baseLeft = rect.left;
    const baseTop = rect.top;
    const isPv = el.id === 'appearance-preview';
    const pvMode = isPv ? (el.dataset.previewMode || 'dark') : '';

    const walk = (node, isRoot) => {
      if (node.nodeType === Node.TEXT_NODE) {
        if (node.parentElement) drawTextNode(offCtx, node, getComputedStyle(node.parentElement), baseLeft, baseTop);
        return;
      }
      if (node.nodeType !== Node.ELEMENT_NODE || node.tagName === 'CANVAS' || node.classList.contains('pv-split-glint')) return;
      if (isPv && node.classList.contains('pv-layer')) {
        if (pvMode === 'dark' && node.dataset.pvTheme === 'light') return;
        if (pvMode === 'light' && node.dataset.pvTheme === 'dark') return;
      }
      const cs = getComputedStyle(node);
      if (cs.display === 'none' || cs.visibility === 'hidden' || (!isRoot && parseFloat(cs.opacity) < 0.05)) return;
      if (node.tagName.toLowerCase() === 'svg') { drawInlineSvg(offCtx, node, baseLeft, baseTop); return; }
      const nr = node.getBoundingClientRect();
      if (nr.width > 0 && nr.height > 0) {
        const x = nr.left - baseLeft;
        const y = nr.top - baseTop;
        const radius = parseFloat(cs.borderTopLeftRadius) || 0;
        if (!isRoot && parseAlpha(cs.backgroundColor) > 0.04 && (nr.width * nr.height < 42000 || node.classList.contains('dark-session') || node.classList.contains('pv-head') || node.classList.contains('dl-plat'))) {
          drawBoxShape(offCtx, x, y, nr.width, nr.height, radius);
          offCtx.fillStyle = cs.backgroundColor;
          offCtx.fill();
        }
        const bw = parseFloat(cs.borderTopWidth) || 0;
        if (bw > 0 && parseAlpha(cs.borderTopColor) > 0.05) {
          drawBoxShape(offCtx, x + 0.5, y + 0.5, Math.max(0, nr.width - 1), Math.max(0, nr.height - 1), radius);
          offCtx.strokeStyle = cs.borderTopColor;
          offCtx.lineWidth = Math.max(1.2, bw);
          offCtx.stroke();
        }
      }
      for (let child = node.firstChild; child; child = child.nextSibling) walk(child, false);
    };
    walk(el, true);

    const img = offCtx.getImageData(0, 0, w, h).data;
    const docLeft = baseLeft + (window.scrollX || 0);
    const docTop = baseTop + (window.scrollY || 0);
    const ptsPos = [];
    const ptsCol = [];
    const s = Math.max(2, Math.round(step));
    for (let y = 0; y < h; y += s) {
      const yMax = Math.min(h, y + s);
      for (let x = 0; x < w; x += s) {
        const xMax = Math.min(w, x + s);
        let sumR = 0, sumG = 0, sumB = 0, sumA = 0, maxA = 0;
        for (let py = y; py < yMax; py++) {
          const rowOff = py * w * 4;
          for (let px = x; px < xMax; px++) {
            const idx = rowOff + px * 4;
            const a = img[idx + 3];
            if (a > 0) { sumR += img[idx] * a; sumG += img[idx + 1] * a; sumB += img[idx + 2] * a; sumA += a; if (a > maxA) maxA = a; }
          }
        }
        if (maxA < 22 || sumA <= 0) continue;
        const avgA = sumA / ((xMax - x) * (yMax - y));
        ptsPos.push(docLeft + (x + xMax) * 0.5, docTop + (y + yMax) * 0.5);
        ptsCol.push(Math.round(sumR / sumA), Math.round(sumG / sumA), Math.round(sumB / sumA), Math.min(255, Math.round(avgA * 0.65 + maxA * 0.45)));
      }
    }
    return { el, docTop, docBot: docTop + h, height: h, ptsPos, ptsCol };
  }

  function rebuildAsync() {
    const jobId = ++rebuildJobId;
    syncHeroBottom();
    syncTargets();
    const prevMap = new Map(batches.map((b) => [b.el, b]));
    const step = window.innerWidth < 720 ? 3 : 2;
    const rawBatches = [];
    let totalPts = 0;
    let idx = 0;
    const chunk = () => {
      if (jobId !== rebuildJobId) return;
      const end = performance.now() + 4.5;
      while (idx < targets.length && performance.now() < end) {
        const res = rasterizeTarget(targets[idx++], step);
        if (!res) continue;
        const count = res.ptsPos.length / 2;
        const prev = prevMap.get(res.el);
        const curOp = prev ? prev.lastAlpha : (parseFloat(res.el.style.opacity) || 0);
        rawBatches.push({
          el: res.el, docTop: res.docTop, docBot: res.docBot, height: res.height,
          offset: totalPts, count, ptsPos: res.ptsPos, ptsCol: res.ptsCol,
          lastAlpha: curOp, lastPtrNone: curOp < 0.05,
        });
        totalPts += count;
      }
      if (idx < targets.length) { requestAnimationFrame(chunk); return; }
      activeStep = step;
      const posArr = new Float32Array(totalPts * 2);
      const colArr = new Uint8Array(totalPts * 4);
      for (let i = 0; i < rawBatches.length; i++) {
        const b = rawBatches[i];
        posArr.set(b.ptsPos, b.offset * 2);
        colArr.set(b.ptsCol, b.offset * 4);
        delete b.ptsPos;
        delete b.ptsCol;
      }
      batches = rawBatches;
      gl.bindBuffer(gl.ARRAY_BUFFER, posBuf);
      gl.bufferData(gl.ARRAY_BUFFER, posArr, gl.STATIC_DRAW);
      gl.bindBuffer(gl.ARRAY_BUFFER, colBuf);
      gl.bufferData(gl.ARRAY_BUFFER, colArr, gl.STATIC_DRAW);
      wake();
    };
    requestAnimationFrame(chunk);
  }

  function scheduleRebuild(delay = 140) {
    window.clearTimeout(rebuildTid);
    rebuildTid = window.setTimeout(() => { resize(); rebuildAsync(); }, delay);
  }

  function rowTargetFor(docRowY, h, maxScroll) {
    if (docRowY <= heroBottom) return 1;
    const band = Math.max(cfg.band, 1);
    let line = Math.min(Math.max(cfg.point, 0), 1) * h;
    if (maxScroll <= 1) line = h + band;
    else {
      const endP = Math.min(Math.max((scrollSmooth - (maxScroll - h * 0.5)) / (h * 0.5), 0), 1);
      line += (h + band - line) * endP * endP;
    }
    return Math.min(Math.max((line + band - (docRowY - scrollSmooth)) / band, 0), 1);
  }

  function smoothstep(edge0, edge1, x) {
    const t = Math.max(0, Math.min(1, (x - edge0) / Math.max(edge1 - edge0, 1e-4)));
    return t * t * (3 - 2 * t);
  }

  function render(now) {
    if (document.hidden) { rafId = 0; return; }
    const dt = Math.min(0.05, Math.max(0.001, (now - lastTime) * 0.001));
    lastTime = now;
    const rawY = window.scrollY || 0;
    const deltaY = rawY - lastScrollY;
    lastScrollY = rawY;
    scrollSmooth += (rawY - scrollSmooth) * (1 - Math.exp(-dt / cfg.smoothing));
    lag = Math.max(-400, Math.min(400, lag + deltaY)) * Math.exp(-dt / 0.22);

    const vh = viewH || window.innerHeight;
    const docH = Math.max(vh, document.documentElement.scrollHeight);
    const maxScroll = Math.max(0, docH - vh);
    const winStart = Math.floor(rawY / ROW_STEP);
    const winLen = Math.ceil(vh / ROW_STEP) + 4;
    const docRows = Math.max(1, Math.ceil(docH / ROW_STEP));

    if (rowProgress.length !== docRows) {
      const next = new Float32Array(docRows);
      for (let i = 0; i < docRows; i++) next[i] = rowTargetFor((i + 0.5) * ROW_STEP, vh, maxScroll);
      rowProgress = next;
    }
    if (rowWindowBytes.length !== winLen * 4) rowWindowBytes = new Uint8Array(winLen * 4);

    let rowsAnimating = false;
    let minP = 1;
    for (let i = 0; i < docRows; i++) {
      const target = rowTargetFor((i + 0.5) * ROW_STEP, vh, maxScroll);
      let p = rowProgress[i];
      const inWin = i >= winStart - 4 && i < winStart + winLen + 4;
      if (p !== target) {
        if (!inWin) p = target;
        else {
          p = p < target ? Math.min(p + dt / cfg.settle, target) : Math.max(p - dt / (cfg.settle * 0.6), target);
          if (p !== target) rowsAnimating = true;
        }
        rowProgress[i] = p;
      }
      if (inWin && p < minP) minP = p;
    }
    for (let j = 0; j < winLen; j++) {
      const idx = winStart + j;
      const byte = Math.max(0, Math.min(255, Math.round((idx >= 0 && idx < docRows ? rowProgress[idx] : 1) * 255)));
      const off = j * 4;
      rowWindowBytes[off] = rowWindowBytes[off + 1] = rowWindowBytes[off + 2] = byte;
      rowWindowBytes[off + 3] = 255;
    }
    gl.activeTexture(gl.TEXTURE0);
    gl.bindTexture(gl.TEXTURE_2D, rowTex);
    if (rowTexWidth !== winLen) {
      rowTexWidth = winLen;
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, winLen, 1, 0, gl.RGBA, gl.UNSIGNED_BYTE, rowWindowBytes);
    } else {
      gl.texSubImage2D(gl.TEXTURE_2D, 0, 0, 0, winLen, 1, gl.RGBA, gl.UNSIGNED_BYTE, rowWindowBytes);
    }

    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);

    const maxRow = docRows - 1;
    const cullPad = cfg.spread + cfg.swirl + 140;

    let anyActive = false;
    let bound = false;
    for (let i = 0; i < batches.length; i++) {
      const b = batches[i];
      const rStart = Math.max(0, Math.min(maxRow, Math.floor(b.docTop / ROW_STEP)));
      const rMid = Math.max(rStart, Math.min(maxRow, Math.floor((b.docTop + b.height * 0.42) / ROW_STEP)));
      const rEnd = Math.max(rStart, Math.min(maxRow, Math.floor(b.docBot / ROW_STEP)));
      const pTop = rowProgress[rStart];
      const pMid = rowProgress[rMid];
      const pBot = rowProgress[rEnd];

      // Pure GPU opacity crossfade — zero CSS mask-image layer promotion flicker
      let alpha;
      if (pBot >= 0.92) alpha = 1;
      else if (pTop <= 0.22) alpha = 0;
      else alpha = Math.round(smoothstep(0.24, 0.88, pTop * 0.45 + pMid * 0.55) * 100) / 100;

      if (alpha !== b.lastAlpha) {
        b.lastAlpha = alpha;
        b.el.style.opacity = String(alpha);
      }
      const ptrNone = alpha < 0.05;
      if (ptrNone !== b.lastPtrNone) {
        b.lastPtrNone = ptrNone;
        b.el.style.pointerEvents = ptrNone ? 'none' : '';
      }

      if (pBot >= 0.96 || b.count === 0) continue;
      if (b.docBot < rawY - cullPad || b.docTop > rawY + vh + cullPad) continue;

      anyActive = true;
      if (!bound) {
        bound = true;
        gl.useProgram(program);
        gl.bindBuffer(gl.ARRAY_BUFFER, posBuf);
        gl.enableVertexAttribArray(locHome);
        gl.vertexAttribPointer(locHome, 2, gl.FLOAT, false, 0, 0);
        gl.bindBuffer(gl.ARRAY_BUFFER, colBuf);
        gl.enableVertexAttribArray(locColor);
        gl.vertexAttribPointer(locColor, 4, gl.UNSIGNED_BYTE, true, 0, 0);
        gl.uniform1i(u.rowTex, 0);
        gl.uniform2f(u.res, viewW, vh);
        gl.uniform1f(u.density, activeStep);
        gl.uniform1f(u.rowCount, winLen);
        gl.uniform1f(u.rowStep, ROW_STEP);
        gl.uniform1f(u.winStart, winStart);
        gl.uniform1f(u.stagger, cfg.stagger);
        gl.uniform1f(u.spread, cfg.spread);
        gl.uniform1f(u.gravity, cfg.gravity);
        gl.uniform1f(u.drift, cfg.drift);
        gl.uniform1f(u.swirl, cfg.swirl);
        gl.uniform1f(u.time, (now - startTime) * 0.001);
        gl.uniform1f(u.fade, cfg.fade);
        gl.uniform1f(u.size, cfg.size);
        gl.uniform1f(u.dpr, dpr);
        gl.uniform1f(u.lag, lag);
        gl.uniform1f(u.scroll, rawY);
      }
      gl.drawArrays(gl.POINTS, b.offset, b.count);
    }

    if (rowsAnimating || anyActive || minP < 0.996 || Math.abs(rawY - scrollSmooth) > 0.35 || Math.abs(lag) > 0.35) {
      rafId = requestAnimationFrame(render);
    } else {
      rafId = 0;
    }
  }

  function wake() {
    if (document.hidden || rafId) return;
    lastTime = performance.now();
    rafId = requestAnimationFrame(render);
  }

  resize();
  window.addEventListener('scroll', wake, { passive: true });
  window.addEventListener('resize', () => scheduleRebuild(160), { passive: true });
  if ('ResizeObserver' in window) {
    new ResizeObserver(() => {
      const cr = canvas.getBoundingClientRect();
      if (Math.abs(cr.width - viewW) > 0.5 || Math.abs(cr.height - viewH) > 0.5) scheduleRebuild(120);
    }).observe(canvas);
  }
  document.addEventListener('visibilitychange', () => { if (!document.hidden) wake(); });

  let started = false;
  const startInit = () => { if (started) return; started = true; rebuildAsync(); };
  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(startInit);
    window.setTimeout(startInit, 500);
  } else {
    window.setTimeout(startInit, 60);
  }

  return {
    mode: 'webgl-fallback',
    active: true,
    setTheme() { scheduleRebuild(60); },
    rebuild() { scheduleRebuild(60); },
    requestPaint() {},
    destroy() { cancelAnimationFrame(rafId); canvas.remove(); },
  };
}

// ============================================================================
// Public Entry: Priority HTML-in-Canvas (Post-Hero Sticky, Native Scroll) → WebGL1 Fallback
// ============================================================================
export function initParticleScroll(callbacks = {}) {
  const noop = {
    mode: 'none',
    active: false,
    setTheme() {},
    rebuild() {},
    requestPaint() {},
    destroy() {},
  };

  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    return noop;
  }

  // Priority Mode 1: Native HTML-in-Canvas + WebGL2 wrapping ONLY post-Hero sections (native scrollbar)
  if (supportsHtmlInCanvas()) {
    const main = document.getElementById('top');
    const hero = main?.querySelector('.hero');
    const footer = document.querySelector('footer.footer');
    if (main && hero) {
      const postNodes = [];
      let cur = hero.nextSibling;
      while (cur) {
        postNodes.push(cur);
        cur = cur.nextSibling;
      }

      const host = document.createElement('div');
      host.className = 'ps-post-hero';
      host.id = 'ps-post-hero';

      const stage = document.createElement('div');
      stage.className = 'ps-sticky-stage';
      stage.id = 'ps-sticky-stage';

      const source = document.createElement('canvas');
      source.className = 'ps-source';
      source.id = 'ps-source';
      source.setAttribute('layoutsubtree', 'true');

      const content = document.createElement('div');
      content.className = 'ps-content';
      content.id = 'ps-content';

      const flow = document.createElement('div');
      flow.className = 'ps-flow';
      flow.id = 'ps-flow';

      const output = document.createElement('canvas');
      output.className = 'ps-output';
      output.id = 'ps-output';
      output.setAttribute('aria-hidden', 'true');

      const footerParent = footer?.parentNode || null;
      const footerAnchor = footer?.nextSibling || null;

      postNodes.forEach((n) => flow.appendChild(n));
      if (footer) flow.appendChild(footer);
      content.appendChild(flow);
      source.appendChild(content);
      stage.appendChild(source);
      stage.appendChild(output);
      host.appendChild(stage);
      main.appendChild(host);

      document.documentElement.classList.add('has-particle-scroll');

      const instance = createStickyHtmlInCanvas(
        { host, stage, source, content, flow, output },
        SANDSTORM_PRESET,
        callbacks,
      );

      if (instance) {
        const onInteract = () => window.requestAnimationFrame(() => instance.requestPaint());
        content.addEventListener('click', onInteract, { passive: true });
        content.addEventListener('input', onInteract, { passive: true });
        content.addEventListener('pointerup', onInteract, { passive: true });

        return {
          mode: 'html-in-canvas',
          active: true,
          setTheme() { window.requestAnimationFrame(() => instance.requestPaint()); },
          rebuild() { window.requestAnimationFrame(() => instance.requestPaint()); },
          requestPaint() { instance.requestPaint(); },
          destroy() {
            content.removeEventListener('click', onInteract);
            content.removeEventListener('input', onInteract);
            content.removeEventListener('pointerup', onInteract);
            instance.destroy();
          },
        };
      }

      // Restore DOM cleanly if WebGL2 context creation fails
      document.documentElement.classList.remove('has-particle-scroll');
      postNodes.forEach((n) => main.appendChild(n));
      if (footer && footerParent) footerParent.insertBefore(footer, footerAnchor);
      host.remove();
    }
  }

  // Fallback Mode 2: Flicker-free Universal WebGL1 Sandstorm on native scroll
  return createWebGLFallback() || noop;
}
