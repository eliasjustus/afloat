R"glsl(
in vec2 uv;
layout(location = 0) out vec4 o;
#ifdef TELLS
layout(location = 1) out vec4 told;
layout(location = 2) out vec4 toldInk;
layout(location = 3) out vec4 toldWaves;
#endif

void main()
{
    vec2 w = waked(uv), under = uv;
    if (roam > 0.) under -= roam * w / (1. + 1.2 * length(w)) * .030 * art.z / size;
    if (plucks > 0) { // seen through the folds a string bends with them, and the rougher they are the softer it is
        vec2 fold = texture(slopes, since(under)).xy;
        shivers = shiver(under + .05 * fold * art.z / size, 1. + 5. * dot(fold, fold));
    }
    Look l = look(under);
    vec4 d = inked(under);
#ifdef TELLS
    told = vec4(l.light, l.soft, l.lean);
    toldInk = d;
    toldWaves = vec4(w, 0, 0);
#endif
    float words = texture(quiet, uv).r, swell = roam * (1. - exp(-1.6 * length(w))), calm = words * (1. - .88 * swell); // a wave is seen round words too
    vec2 T = sheet(riverAt(under + .02 * l.lean));
    vec3 r = metal(l, d, mix(texture(toneWas, T).rgb, texture(tone, T).rgb, change), calm);
    vec3 c = d.rgb / max(d.a, .02);
    c = mix(vec3(.55, .6, .68), c / max(max(c.r, c.g), max(c.b, .05)), .6);

    float crest = max(0., dot(w, vec2(-.35, -.94))) / (1. + .5 * length(w));
    r = r * (1. + .55 * clamp(dot(w, vec2(-.3, -.9)), -1., 1.6)) + c * crest * crest / (.35 + crest) * .30 * (.35 + .8 * roam + 2.6 * l.soft) * (1. - .6 * calm);
    r /= 1. + swell * max(lum(r) - mix(.32, .15, words), 0.) * mix(2.2, 5., words);
    float string = shivers.w * (1. - .75 * words) * clamp(7.5 * lum(r) + .1, .25, 2.1); // it catches in the folds
    r += (2.25 * c + .37 * r / max(lum(r), .05)) * string;
    if (answer.y > 0. && lamp.z > 0.) {
        vec2 v = (uv * size - lamp.xy) / art.z;
        float q = dot(v, v), face = max(0., dot(l.lean, -v / sqrt(q + .012))), near = exp(-q / .055) * lamp.z * answer.y * (1. - .7 * words);
        r *= 1. + near * (1.1 + 2.2 * face);
        r += (c * .8 + .2) * near * (.035 + .55 * face * face + .9 * face * l.light);
    }
    if (stock.a > 0.) {
        vec3 p = printed(l, d, calm);
        p *= 1. + .16 * clamp(dot(w, vec2(-.3, -.9)), -1., 1.);
        p = mix(p, c * .8, min(.75, 1.5 * string)); // on paper it is ink
        if (answer.y > 0. && lamp.z > 0.) {
            vec2 v = (uv * size - lamp.xy) / art.z;
            p += (1. - p) * exp(-dot(v, v) / .055) * lamp.z * answer.y * .35 * (1. - .7 * words);
        }
        r = mix(r, p, stock.a);
    }
    o = vec4(r + (hash(gl_FragCoord.xy * .37) - .5) / 255., 1); // the noise hides the steps between dark colours
}
)glsl"
