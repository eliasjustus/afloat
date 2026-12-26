R"glsl(
// The colours the cover gives off, carried by the water. Linear light, the fourth value is how much of it is there.
uniform sampler2D was, flow, rim, rimWas;
uniform float moving, closed, dt, time, run, pour, pool, inlet, reach, begun, wide;
uniform vec4 leakAt, leakInk; // what a hand is on: its middle and half its size in pixels; its colour, and how much it gives
uniform float leakLayer;      // of its picture, if it has one
uniform sampler2DArray leakFrom;

void main()
{
    vec2 s = covers(uv), px = 1. / vec2(textureSize(was, 0)), v = texture(flow, uv).zw, at = uv - v * dt * art.z / size;
    vec2 e = s - clamp(s, -.5, .5);
    float far = length(e), inner = max(abs(s.x), abs(s.y)), awake = 1. - .8 * pool;
    vec4 c = max(cubic(was, at), 0.);
    vec4 n = texture(was, at + px * vec2(wide, 0)) + texture(was, at - px * vec2(wide, 0)) + texture(was, at + px * vec2(0, wide)) + texture(was, at - px * vec2(0, wide));
    c = mix(c, n * .25, min(.8, dt * (2.2 + 2.6 * min(1.5, far))));
    c *= exp(-dt * min(1., run * 14.) * awake / (12. * (span > 1.01 ? 2.5 * span * span : 1.))); // they last as far as the river is wide
    if (begun > .5) { // a river that begins has its colours already
        float q = 4. * noise(uv * vec2(2.3 * span, 1.7) + 3.);
        vec4 k = texture(rim, vec2(q * .25, .5));
        float a = (.15 + .5 * noise(uv * vec2(3.1 * span, 2.6) + 11.)) * k.a;
        c = vec4(k.rgb * a, a);
    }

    // What was under the cover a step ago has come over its rim since: coloured there and then, or fast water carries beads.
    float source = 1. - ease(far / reach), ago = 0.;
    vec2 b = covers(at), rimAt = s;
    if (inner > .5) {
        float k = over(b, s);
        if (k >= 0.) { rimAt = b + (s - b) * k; ago = dt * (1. - k); source = 1.; }
    }
    if (source > 0. && inner > .44) {
        float q = side(rimAt), then = time - ago, jet = noise(vec2(q * 3.1, then * .23)) * .65 + noise(vec2(q * 8., then * .5 + 5.)) * .35;
        vec4 k = mix(texture(rimWas, vec2(q * .25, .5)), texture(rim, vec2(q * .25, .5)), inlet);
        float a = clamp(.16 + .80 * smoothstep(.18, .82, jet) + pour * .5, 0., 1.) * k.a;
        c = mix(c, vec4(k.rgb * a, a), source * min(1., run * 56.) * awake * min(1., dt * 40.));
    }

    if (leakInk.a > .002) {
        vec2 q = (uv * size - leakAt.xy) / leakAt.zw;
        float a = exp(-dot(q, q) * .75) * (.55 + .45 * smoothstep(.2, .7, noise(vec2(uv.y * size.y / art.z * 11., time * 1.7))));
        if (a > .01) {
            vec3 k = leakLayer < 0. ? leakInk.rgb : textureLod(leakFrom, vec3(clamp(q * .5 + .5, .04, .96), leakLayer), 4.).rgb;
            c = mix(c, vec4(k * k * .9, .9), a * leakInk.a * (1. - exp(-dt * 6.)));
        }
    }

    float within = smoothstep(.49, .42, inner) * .8 * (1. - closed);
    if (within > 0.) c = mix(c, around(was, .22, 1., 0.), within);
    float melt = moving * smoothstep(.12, .0, abs(inner - .5));
    if (melt > 0.) c = mix(c, around(was, .05, time, 0.), melt * .6);
    o = c;
}
)glsl"
