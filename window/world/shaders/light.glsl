R"glsl(
// How the river takes the light. Shared by the water and by everything that lies in it.
uniform sampler2D bath, slopes, colour, flow, tone, toneWas, quiet, wake;
uniform vec2 answer; // how the water answers a hand: with a wake, with a light
uniform float roam;  // waves of a bar that is pulled: what lies under them bends
uniform vec4 lamp;
uniform vec4 stock, second; // a light river's two colours; how light it is, and how dark what is written on it

uniform sampler2D apart, apartInk; // the picture before the last stirring, gone on with the current till then, without the one after it
uniform float since_, change, vivid, vividWas, rest_; // rest_: how much of that is left

// What the music plucks: strands of the river, like strings. For each which one, where on it in covers from the river's left
// end, how far the light and the trembling have come by now, both ways, and how hard: less than 0 a fine one.
uniform int plucks;
uniform vec4 pluck[8];
uniform float riverRuns; // the river's speed, by which its strands are told
// How far aside it lies here in covers, how much lighter that part of the river is, how much a string shines: the river's
// own picture asks once for it.
vec4 shivers = vec4(0);
vec4 shiver(vec2 u, float rough)
{
    vec2 p = riverAt(u);
    vec4 here = texture(flow, p);
    float goes = max(length(here.zw), .02), aside = 0., taut = smoothstep(.3, .8, goes / riverRuns); // slack water has none
    if (taut == 0.) return vec4(0);
    float x = p.x * (1. + windowed) * size.x / measure;
    vec2 lit = vec2(0);
    for (int k = 0; k < plucks; k++) {
        vec4 s = pluck[k];
        bool fine = s.w < 0.;
        float off = (here.y - s.x) * riverRuns / goes, ends = 1. - off * off / (fine ? .012 : .06); // in covers
        if (ends < 0.) continue;
        vec2 far = (x - s.y + vec2(-s.z, s.z)) * vec2(1, -1) / .7; // beyond where it has come to, more than 0
        vec2 there = abs(s.w) * taut * exp(mix(far, -9. * far * far, step(0., far)));
        float bends = .7 * there.x * cos(6. * far.x) + .5 * there.y * cos(6. * far.y), near = off / (fine ? .05 : .13), line = (off + .015 * bends) / ((fine ? .0057 : .010) * rough);
        near = exp(-near * near);
        aside += near * bends;
        lit += vec2(near * abs(bends), (.8 * there.x + .6 * there.y) * (exp(-line * line) + .15 / (1. + .15 * line * line)) * ends / sqrt(rough));
    }
    return vec4(vec2(-here.w, here.z) / goes * aside * .03, lit);
}
// Between two stirrings the picture goes on with the current. Where a stirring made something else of it (at the cover's
// rim above all, where water comes and goes) it doesn't jump there, it goes over till the next.
vec2 since(vec2 u) {
    vec2 p = riverAt(u) + shivers.xy * measure / size * (1.-.5*windowed);
    return p - texture(flow,p).zw * since_ * measure / size * (1.-.5*windowed);
}
// High water catches more light than low water.
float lifts(vec2 u) { float h = texture(flow, u).x; return 1. + clamp(h * (h < 0. ? 1.3 : 2.), -.5, .8); }
vec4 inked(vec2 u) { u = since(u); vec4 d = texture(colour, u); return rest_ > 0. ? max(d + rest_ * texture(apartInk, u), 0.) : d; }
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
#ifdef TOLD // the water has told at every place what it is like there: see World::tells
uniform sampler2D told, toldInk, toldWaves;
Look lookHere(vec2 u) { vec4 k = texture(told, vec2(u.x, 1. - u.y)); return Look(k.x, k.y, k.zw); }
vec4 inkHere(vec2 u) { return texture(toldInk, vec2(u.x, 1. - u.y)); }
vec2 wakedHere(vec2 u) { return texture(toldWaves, vec2(u.x, 1. - u.y)).xy; }
#else
Look look(vec2 u);
Look lookHere(vec2 u) { return look(u); }
vec4 inkHere(vec2 u) { return inked(u); }
vec2 wakedHere(vec2 u) { return waked(u); }
#endif
Look look(vec2 u)
{
    vec2 screen = u;
    u = since(u);
    vec4 k = texture(slopes, u);
    vec4 a = rest_ > 0. ? rest_ * texture(apart, u) : vec4(0);
    vec2 n = k.xy + a.zw, w = waked(screen) * 2.6;
    n /= max(1., length(n) * 1.001);
    if (dot(w, w) > 1e-6) { n = n / sqrt(max(1. - dot(n, n), .01)) + w; n /= sqrt(1. + dot(n, n)); }
    float up = lifts(u) * (1. + 1.2 * shivers.z);
    return Look(max(((softly(bath, u, 0.).r + stands) * 1.25 - .25 * k.w) * up + a.x, 0.), k.z * up + a.y, n);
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
    // Grazing light picks out the folds even when the ink and paper are close.
    float glint = smoothstep(.015,.53, rise) * (.72 + .28*smoothstep(.04,.23,fold));
    c += calm * second.a * ((1. - c) * glint * .77 - c * .36 * smoothstep(.02,.48,-rise));
    // No tone goes far where words would be lost on it. That holds everywhere: only round words it would show as a patch.
    float bright = max(dot(pow(c, vec3(2.2)), vec3(.2126, .7152, .0722)), 1e-4), less = .42 - .17 * words;
    float most = mix(min(bright, .145 + (bright - .145) * less), max(bright, .37 + (bright - .37) * less), second.a);
    return clamp(c * pow(most / bright, 1. / 2.2), 0., 1.);
}
)glsl"
