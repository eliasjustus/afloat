R"glsl(
// How the river takes the light. Shared by the water and by everything that lies in it.
uniform sampler2D bath, slopes, colour, flow, tone, toneWas, quiet, wake;
uniform float since_, change, vivid, vividWas;
uniform vec2 answer; // how the water answers a hand: with a wake, with a light
uniform float roam;  // waves of a bar that is pulled: what lies under them bends
uniform vec4 lamp;
uniform vec4 stock, second; // a light river's two colours; how light it is, and how dark what is written on it

// Between two stirrings the picture goes on with the current.
vec2 since(vec2 u) { return since_ > 0. ? u - texture(flow, u).zw * since_ * art.z / size : u; }
// How the waves lean.
vec2 waked(vec2 u)
{
    if (answer.x <= 0.) return vec2(0);
    vec2 e = 1.7 / vec2(textureSize(wake, 0)), w = vec2(texture(wake, u + vec2(e.x, 0)).r - texture(wake, u - vec2(e.x, 0)).r, texture(wake, u + vec2(0, e.y)).r - texture(wake, u - vec2(0, e.y)).r);
    if (roam > 0.) { // before a wave the water is pressed to an edge: over a wider way it is round
        vec2 a = 2.3 * e, b = 4.6 * e;
        w = mix(w, .5 * vec2(texture(wake, u + vec2(a.x, a.y)).r - texture(wake, u + vec2(-a.x, a.y)).r + texture(wake, u + vec2(a.x, -a.y)).r - texture(wake, u - a).r,
                             texture(wake, u + a).r - texture(wake, u + vec2(a.x, -a.y)).r + texture(wake, u + vec2(-a.x, a.y)).r - texture(wake, u - a).r) / 2.3 * .5
                      + .5 * vec2(texture(wake, u + vec2(b.x, 0)).r - texture(wake, u - vec2(b.x, 0)).r, texture(wake, u + vec2(0, b.y)).r - texture(wake, u - vec2(0, b.y)).r) / 4.6, .92 * roam);
    }
    return .6 * w * answer.x * 4.;
}
struct Look { float light, soft; vec2 lean; };
Look look(vec2 u)
{
    u = since(u);
    vec4 k = texture(slopes, u);
    vec2 n = k.xy, w = waked(u) * 2.6;
    if (dot(w, w) > 1e-6) { n = n / sqrt(max(1. - dot(n, n), .01)) + w; n /= sqrt(1. + dot(n, n)); }
    return Look(softly(bath, u, 0.).r * 1.25 - .25 * k.w, k.z, n);
}
// The light on the metal. Round words it is calmer.
float shine(vec2 n, float words)
{
    float up = -n.y, a = up - .36 + .25 * n.x, b = up + .50 - .3 * n.x;
    float m = .30 + .95 * ease((up + .3 * n.x + .75) / 1.7) + 1.5 * exp(-a * a / .04) + .55 * exp(-b * b / .0225);
    return mix(m, .62 + .25 * ease((up + .9) / 1.8) + m * .12, words * .9);
}
vec3 metal(Look l, vec4 d, vec3 own, float words)
{
    float m = shine(l.lean, words), S = .8, A = (1. - S) * (1. + .35 * S) + S * (1.15 * m + .8 * max(m - 1.2, 0.)), B = S * .018 * m;
    float v = A * mix(l.light, l.soft, .7 * max(words, .35 * S)) + B;
    float much = min((1. - exp(-2.4 * d.a)) * 1.25 * .62, .95);
    vec3 t = sqrt(d.rgb / max(d.a, .002) + 1e-6);
    float mean = lum(t), lift = 1. / max(mix(mean, .5, .55), .12);
    float top = max(max(t.r, t.g), max(t.b, .02)), pure = (top - min(t.r, min(t.g, t.b))) / top;
    float rich = 1.2 + mix(vividWas, vivid, change) * 1.5 * exp(-pure * pure * 4.5) * ease(pure * 9.);
    vec3 c = clamp(mean + (t - mean) * rich, 0., 1.) * lift, r = mix(vec3(1), own, .40) * v * (1. - much) + c * much * (v * .95 + .022);
    float g = lum(r);
    r = mix(r, vec3(g), ease((g - .55) / .55) * .35);
    r /= 1. + max(g - .42, 0.) * 1.1;
    g = lum(r);
    return r / (1. + words * max(g - .20, 0.) * 2.4);
}
// The same river printed on light paper: its folds are the paper's own shade, its colours lie in it like ink.
vec3 printed(Look l, vec4 d, float words)
{
    float up = -l.lean.y, side = l.lean.x, fold = mix(l.light, l.soft, .35 + .4 * words);
    float rise = clamp((up + .3 * side) * .9, -1., 1.), deep = 1. - smoothstep(.02, .42, fold), broad = 1. - smoothstep(.05, .34, l.soft);
    vec3 c = mix(stock.rgb, second.rgb, .75 * broad);
    vec3 t = sqrt(d.rgb / max(d.a, .002) + 1e-6);
    t /= max(max(t.r, t.g), max(t.b, .05));
    float much = (1. - exp(-1.6 * d.a)) * (1. - .55 * words);
    c *= mix(vec3(1), t, much * mix(.30, .42, second.a));
    float calm = 1. - .62 * words;
    c *= 1. + calm * (mix(.16, .07, second.a) * max(rise, 0.) - .13 * max(-rise, 0.) - mix(.16, .11, second.a) * deep);
    float white = calm * smoothstep(.72, 1., up - .25 * side) * smoothstep(.10, .5, fold); // where it catches the light
    c = clamp(c + (1. - c) * white * mix(.10, .45, second.a), 0., 1.);
    // No tone goes far where words would be lost on it. That holds everywhere: only round words it would show as a patch.
    float bright = max(dot(pow(c, vec3(2.2)), vec3(.2126, .7152, .0722)), 1e-4), less = .42 - .17 * words;
    float most = mix(min(bright, .145 + (bright - .145) * less), max(bright, .37 + (bright - .37) * less), second.a);
    return clamp(c * pow(most / bright, 1. / 2.2), 0., 1.);
}
)glsl"
