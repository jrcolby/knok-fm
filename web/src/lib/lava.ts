// A Gray-Scott reaction-diffusion simulation that can only grow inside drifting
// lava lamp blobs, drawn with an ordered dither in the site's colors.

const DOT = 3; // CSS pixels per dither dot
const CELL = 6; // CSS pixels per simulation cell
const SPEED = 0.56;
const STEPS_PER_FRAME = 3;
const FRAME_MS = 32;
const WARMUP_STEPS = 1400; // enough for the first pattern to form
const WARMUP_STEPS_PER_FRAME = 35;

const VERTEX = `#version 300 es
void main() {
  vec2 p = vec2((gl_VertexID << 1) & 2, gl_VertexID & 2);
  gl_Position = vec4(p * 2. - 1., 0, 1);
}`;

const COMMON = `#version 300 es
precision highp float;
uniform sampler2D state;
uniform vec2 size;
uniform float time, aspect;
out vec4 color;

float hash(vec2 p) {
  p = fract(p * vec2(123.34, 456.21));
  p += dot(p, p + 45.32);
  return fract(p.x * p.y);
}
float noise(vec2 p) {
  vec2 i = floor(p), f = fract(p);
  f = f * f * (3. - 2. * f);
  return mix(mix(hash(i), hash(i + vec2(1, 0)), f.x),
             mix(hash(i + vec2(0, 1)), hash(i + vec2(1, 1)), f.x), f.y);
}
// Metaballs that rise and sink out of step with each other
float lava(vec2 p) {
  p += .07 * vec2(noise(p * 2.6 + time * .11) - .5, noise(p * 2.6 + 9. - time * .09) - .5);
  float sum = 0.;
  float fit = sqrt(min(1., aspect / 1.2)); // smaller blobs on narrow screens
  for (int i = 0; i < 10; i++) {
    float k = float(i);
    float r = (.085 + .075 * hash(vec2(k, 3.))) * fit;
    float x = aspect * (fract(k * .618 + .13) + .05 * sin(time * .13 + k * 2.1));
    float y = .5 + .62 * sin(time * (.10 + .07 * hash(vec2(k, 7.))) + k * 2.4);
    vec2 d = p - vec2(x, y);
    d.y *= .86;
    sum += r * r / (dot(d, d) + .0016);
  }
  return sum + .028 / (p.y + .09) + .022 / (1.09 - p.y); // pools at both ends
}
`;

const SIMULATE = `${COMMON}
uniform bool seed;
void main() {
  vec2 uv = gl_FragCoord.xy / size, e = 1. / size;
  if (seed) {
    float b = step(.62, noise(gl_FragCoord.xy * .16)) * step(.4, hash(floor(gl_FragCoord.xy / 3.)));
    color = vec4(1. - .5 * b, .3 * b, 0, 1);
    return;
  }
  // Drift along a slow curl flow
  vec2 q = uv * vec2(aspect, 1.) * 2.2;
  float a = .05, t = time * .05;
  vec2 flow = vec2(noise(q + vec2(0, a) + t) - noise(q - vec2(0, a) + t),
                   noise(q - vec2(a, 0) + t) - noise(q + vec2(a, 0) + t));
  vec2 p = uv - (flow * .10 + vec2(0, .006)) * e;

  vec2 m = texture(state, p).xy;
  vec2 lap = .2 * (texture(state, p + vec2(e.x, 0)).xy + texture(state, p - vec2(e.x, 0)).xy +
                   texture(state, p + vec2(0, e.y)).xy + texture(state, p - vec2(0, e.y)).xy)
           + .05 * (texture(state, p + e).xy + texture(state, p - e).xy +
                    texture(state, p + vec2(e.x, -e.y)).xy + texture(state, p + vec2(-e.x, e.y)).xy) - m;

  // The pattern survives inside a blob and starves outside it
  float inside = smoothstep(.75, 1.25, lava(uv * vec2(aspect, 1.)));
  float feed = .036, kill = mix(.0685, .0590, inside);

  // Now and then a blob sprouts a new dot, so the pattern never dies out
  for (int i = 0; i < 3; i++) {
    float s = time * .45 + float(i) / 3., c = floor(s) + float(i) * 37.;
    vec2 at = vec2(hash(vec2(c, 1.7)), hash(vec2(c, 5.3))) * size;
    float d = (1. - smoothstep(3., 6., distance(gl_FragCoord.xy, at))) * inside * step(fract(s), .25);
    m.y = max(m.y, .32 * d);
    m.x = min(m.x, 1. - .5 * d);
  }

  float r = m.x * m.y * m.y;
  color = vec4(clamp(m + vec2(lap.x - r + feed * (1. - m.x), .5 * lap.y + r - (feed + kill) * m.y), 0., 1.), 0, 1);
}`;

const DRAW = `${COMMON}
uniform vec2 stateSize;
uniform float fade;

// Bicubic, so the small simulation scales up without visible squares
vec4 cubic(float v) {
  vec4 n = vec4(1, 2, 3, 4) - v, s = n * n * n;
  float x = s.x, y = s.y - 4. * s.x, z = s.z - 4. * s.y + 6. * s.x;
  return vec4(x, y, z, 6. - x - y - z) / 6.;
}
float sampleState(vec2 uv) {
  vec2 t = uv * stateSize - .5, f = fract(t);
  t -= f;
  vec4 X = cubic(f.x), Y = cubic(f.y);
  vec4 s = vec4(X.xz + X.yw, Y.xz + Y.yw);
  vec4 o = (t.xxyy + vec2(-.5, 1.5).xyxy + vec4(X.yw, Y.yw) / s) / stateSize.xxyy;
  float sx = s.x / (s.x + s.y), sy = s.z / (s.z + s.w);
  return mix(mix(texture(state, o.yw).y, texture(state, o.xw).y, sx),
             mix(texture(state, o.yz).y, texture(state, o.xz).y, sx), sy);
}
float bayer2(vec2 a) { a = floor(a); return fract(a.x / 2. + a.y * a.y * .75); }
float bayer8(vec2 a) { return bayer2(a * .25) * .0625 + bayer2(a * .5) * .25 + bayer2(a); }

void main() {
  vec2 uv = gl_FragCoord.xy / size;
  float l = lava(uv * vec2(aspect, 1.));
  float body = smoothstep(.85, 1.9, l), halo = smoothstep(.25, 1.3, l);
  float pattern = smoothstep(.10, .30, sampleState(uv));
  float glow = halo * .22 + pattern * (.30 + .35 * body) + body * .10;

  float shade = clamp((glow - .12) * 1.5, 0., 1.) * fade;
  float level = floor(shade * 3. + bayer8(gl_FragCoord.xy) + .004);
  color = vec4(level < .5 ? vec3(.149, .149, .149)
             : level < 1.5 ? vec3(.329, .252, .086)
             : level < 2.5 ? vec3(.455, .338, .052)
             : vec3(.528, .405, .047), 1);
}`;

interface Program {
  program: WebGLProgram;
  uniform: (name: string) => WebGLUniformLocation | null;
}

interface Target {
  texture: WebGLTexture;
  framebuffer: WebGLFramebuffer;
}

function createProgram(gl: WebGL2RenderingContext, fragment: string): Program | null {
  const program = gl.createProgram();
  for (const [type, source] of [
    [gl.VERTEX_SHADER, VERTEX],
    [gl.FRAGMENT_SHADER, fragment],
  ] as const) {
    const shader = gl.createShader(type);
    if (!shader) return null;
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    gl.attachShader(program, shader);
    gl.deleteShader(shader);
  }
  gl.linkProgram(program);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) return null;

  const locations = new Map<string, WebGLUniformLocation | null>();
  return {
    program,
    uniform: (name) => {
      if (!locations.has(name)) {
        locations.set(name, gl.getUniformLocation(program, name));
      }
      return locations.get(name) ?? null;
    },
  };
}

/** Starts the animation, or returns null if this browser can't run it. */
export function startLava(
  canvas: HTMLCanvasElement,
  onRunningChange: (running: boolean) => void
) {
  // Software rendering would eat the CPU, so those browsers get the fallback
  const context = canvas.getContext("webgl2", {
    alpha: false,
    antialias: false,
    powerPreference: "low-power",
    failIfMajorPerformanceCaveat: true,
  });
  if (
    !context ||
    !(
      context.getExtension("EXT_color_buffer_float") ||
      context.getExtension("EXT_color_buffer_half_float")
    )
  ) {
    return null;
  }
  const gl = context;
  const simulate = createProgram(gl, SIMULATE);
  const draw = createProgram(gl, DRAW);
  if (!simulate || !draw) return null;
  gl.bindVertexArray(gl.createVertexArray());

  let front: Target | null = null;
  let back: Target | null = null;
  let stateWidth = 0;
  let stateHeight = 0;
  let aspect = 1;
  let time = Math.random() * 1000; // start somewhere different every visit
  let warmup = 0;
  let paused = false;
  let frame = 0;
  let last = 0;
  let resizeTimer = 0;
  const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");

  const createTarget = (): Target => {
    const texture = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, texture);
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA16F, stateWidth, stateHeight, 0, gl.RGBA, gl.HALF_FLOAT, null);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.MIRRORED_REPEAT);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.MIRRORED_REPEAT);
    const framebuffer = gl.createFramebuffer();
    gl.bindFramebuffer(gl.FRAMEBUFFER, framebuffer);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, texture, 0);
    return { texture, framebuffer };
  };

  const deleteTargets = () => {
    for (const target of [front, back]) {
      if (!target) continue;
      gl.deleteTexture(target.texture);
      gl.deleteFramebuffer(target.framebuffer);
    }
    front = back = null;
  };

  const pass = (
    { program, uniform }: Program,
    framebuffer: WebGLFramebuffer | null,
    width: number,
    height: number
  ) => {
    gl.useProgram(program);
    gl.bindFramebuffer(gl.FRAMEBUFFER, framebuffer);
    gl.viewport(0, 0, width, height);
    gl.bindTexture(gl.TEXTURE_2D, front!.texture);
    gl.uniform2f(uniform("size"), width, height);
    gl.uniform1f(uniform("time"), time);
    gl.uniform1f(uniform("aspect"), aspect);
  };

  const step = (seed = false) => {
    pass(simulate, back!.framebuffer, stateWidth, stateHeight);
    gl.uniform1i(simulate.uniform("seed"), seed ? 1 : 0);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
    [front, back] = [back, front];
  };

  const paint = () => {
    pass(draw, null, canvas.width, canvas.height);
    gl.uniform2f(draw.uniform("stateSize"), stateWidth, stateHeight);
    gl.uniform1f(draw.uniform("fade"), Math.min(1, warmup / WARMUP_STEPS));
    gl.drawArrays(gl.TRIANGLES, 0, 3);
  };

  const tick = (now: number) => {
    frame = requestAnimationFrame(tick);
    if (now - last < FRAME_MS) return;
    const elapsed = Math.min(0.1, (now - last) / 1000);
    last = now;

    // Grow the first pattern over about a second instead of freezing the page
    const warming = warmup < WARMUP_STEPS;
    const still = paused || reducedMotion.matches;
    if (!still) time += elapsed * SPEED;
    const steps = warming ? WARMUP_STEPS_PER_FRAME : STEPS_PER_FRAME;
    for (let i = 0; i < steps; i++) step();
    if (warming) warmup += steps;
    paint();

    if (still && warmup >= WARMUP_STEPS) {
      cancelAnimationFrame(frame);
      frame = 0;
    }
  };

  const run = () => {
    if (!frame) frame = requestAnimationFrame(tick);
  };

  const resize = () => {
    // The wrapper is as tall as the largest viewport, so a phone's address bar
    // sliding away doesn't end up here
    const { clientWidth, clientHeight } = canvas.parentElement!;
    const width = Math.ceil(clientWidth / DOT);
    const height = Math.ceil(clientHeight / DOT);
    if (!width || !height || (width === canvas.width && height === canvas.height && front)) return;
    canvas.width = width;
    canvas.height = height;
    // Whole dots only, or the dither scales unevenly
    canvas.style.width = `${width * DOT}px`;
    canvas.style.height = `${height * DOT}px`;
    aspect = clientWidth / clientHeight;
    stateWidth = Math.ceil(clientWidth / CELL);
    stateHeight = Math.ceil(clientHeight / CELL);
    deleteTargets();
    front = createTarget();
    back = createTarget();
    if (gl.checkFramebufferStatus(gl.FRAMEBUFFER) !== gl.FRAMEBUFFER_COMPLETE) {
      deleteTargets();
      return;
    }
    warmup = 0;
    step(true);
    paint();
    run();
  };

  resize();
  if (!front) return null;

  const observer = new ResizeObserver(() => {
    window.clearTimeout(resizeTimer);
    resizeTimer = window.setTimeout(resize, 200);
  });
  observer.observe(canvas.parentElement!);
  reducedMotion.addEventListener("change", run);

  const stop = () => {
    cancelAnimationFrame(frame);
    window.clearTimeout(resizeTimer);
    observer.disconnect();
    reducedMotion.removeEventListener("change", run);
    canvas.removeEventListener("webglcontextlost", stop);
    deleteTargets();
    onRunningChange(false);
  };
  canvas.addEventListener("webglcontextlost", stop);
  onRunningChange(true);

  return {
    stop,
    setPaused: (value: boolean) => {
      paused = value;
      run();
    },
  };
}
