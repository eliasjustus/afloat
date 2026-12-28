R"glsl(
// The cover's colours lie in long bands far upstream and are carried from there. Linear light, the fourth value is how much
// of it is there.
uniform sampler2D rim, rimWas;
uniform float moving, closed, dt, time, run, pool, inlet, begun, wide;
uniform float front; // how far another song's colours have come by themselves, in shares of the river; 0: they haven't to
uniform vec4 leakAt, leakInk; // what a hand is on: its middle and half its size in pixels; its colour, and how much it gives
uniform float leakLayer;      // of its picture, if it has one
uniform sampler2DArray leakFrom;

void main()
{
    vec2 s = covers(uv), px = 1. / vec2(textureSize(was, 0)), v = texture(flow, uv).zw, at = uv - v * dt * measure / size;
    float inner = max(abs(s.x), abs(s.y)), awake = 1. - .8 * pool;
    vec4 c = max(cubic(was, at), 0.);
    vec4 n = texture(was, at + px * vec2(wide, 0)) + texture(was, at - px * vec2(wide, 0)) + texture(was, at + px * vec2(0, wide)) + texture(was, at - px * vec2(0, wide));
    c = mix(c, n * .25, min(.8, dt * .5));
    c *= exp(-dt * min(1., run * 14.) * awake / (60. * (span > 1.01 ? 2.5 * span * span : 1.))); // they last as far as the river is wide
    float sweeps = front > 0. ? 3. * smoothstep(front, front - .15, uv.x) * smoothstep(1.7, 1.3, front) : 0.;
    vec2 p = course(begun > .5 ? before(uv, 4.5, 90) : sweeps > 0. ? before(uv, 1.2, 20) : uv);
    float q = 2.29 - p.y * 1.25 + .5 * noise(p * vec2(.5, 1.7)) + .9 * noise(p * vec2(.33, 3.4) + 9.);
    vec4 k = mix(texture(rimWas, vec2(q * .25, .5)), texture(rim, vec2(q * .25, .5)), inlet);
    float a = (.15 + .93 * smoothstep(.25, .8, noise(p * vec2(.6, 4.6) + 15.))) * k.a;
    float rises = high(uv); // low water loses its colour, a wave brings it back
    c *= exp(-dt * low(uv) * .55);
    sweeps += 5. * rises;
    a += k.a * .5 * rises;
    c = mix(c, vec4(k.rgb * a, a), max(begun, min(1., dt * ((upstream(uv) * 5. + .25) * min(1., comes * 14.) + .02 * pool + sweeps))));

    if (leakInk.a > .002) {
        vec2 q = (uv * size - leakAt.xy) / leakAt.zw;
        float a = exp(-dot(q, q) * .75) * (.55 + .45 * smoothstep(.2, .7, noise(vec2(uv.y * size.y / measure * 11., time * 1.7))));
        if (a > .01) {
            vec3 k = leakLayer < 0. ? leakInk.rgb : textureLod(leakFrom, vec3(clamp(q * .5 + .5, .04, .96), leakLayer), 4.).rgb;
            c = mix(c, vec4(k * k * .9, .9), a * leakInk.a * (1. - exp(-dt * 6.)));
        }
    }

    float within = smoothstep(.49, .42, inner) * .8 * (1. - closed);
    if (within > 0.) c = mix(c, around(was, .22, 1., 0.), within);
    float melt = moving * smoothstep(.12, .0, abs(inner - .5)) * (1. - closed);
    if (melt > 0.) c = mix(c, around(was, .05, time, 0.), melt * .6);
    o = c;
}
)glsl"
