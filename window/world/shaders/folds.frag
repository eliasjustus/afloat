R"glsl(
// The sheet of the river. It comes in far upstream with long streaks in it. The current carries it along: whatever bends,
// folds and rolls it up on its way is that, and what stands in it.
uniform sampler2D plate;
uniform float dt, time, run, pool, fresh, moving, closed;
uniform float seen; // 1: the cover is one to be seen through

// Folds as the river brings them, at a place in it. pooled: how far they are those of a pool, without streaks.
float folded(vec2 p, float pooled)
{
    p.y *= 2.5;
    // Threads finer than the picture's own dots would only be noise in it.
    vec4 often = vec4(3.1, 8.3, 21., 52.), fits = smoothstep(1., 3., float(textureSize(was, 0).x) * measure / size.x / (2.5 * often));
    vec4 t;
    t.x = noise(p * vec2(.55, often.x));
    t.y = noise(p * vec2(1.1, often.y) + t.x * 1.3);
    t.z = noise(p * vec2(2.2, often.z) + t.y * 2.);
    t.w = noise(p * vec2(3.8, often.w) + t.z * 2.);
    float bank = texture(plate, vec2(.5 + p.x * .13, .4 + p.y * .62)).r;
    if (pooled > 0.) bank = mix(bank, texture(plate, uv * vec2(1.3, 1.1) + .1).r * 1.6, pooled);
    t = mix(t, vec4(.54), pooled);
    return .02 - stands + .65 * (.34 * bank + dot(mix(vec4(.29), t * t, fits), vec4(.20, .15, .10, .05)));
}

void main()
{
    vec2 per = measure / size, s = covers(uv), v = texture(flow, uv).zw;
    v = texture(flow, uv - v * per * dt * .5).zw;
    vec2 at = uv - v * per * dt;
    float h = cubic(was, at).r, inner = max(abs(s.x), abs(s.y)), goes = min(1., comes * 11.);

    float near = softly(was, at, 3. - coarse).r, far = softly(was, at, 4. - coarse).r;
    // Where it is smooth new folds come up, but in slack water they would stay the straight lines they come as.
    float smooth_ = smoothstep(.05, .0, abs(near - far)) * mix(smoothstep(.15, .5, length(v) / comes), 1., pool);
    float new_ = max(fresh, min(1., dt * (upstream(uv) * 6. * min(1., comes * 14.) + .5 * smooth_ * min(1., run * 32.) * (1. - .8 * pool))));
    // The first picture is one of a river that has long been running.
    if (new_ > 0.) h = mix(h, folded(course(fresh > .5 ? before(uv, 4.5, 90) : uv), pool), new_);
    // Being carried takes contrast away, this gives it back. Threads wound up too fine melt into each other.
    // Behind the cover, where title and buttons stand, it is sheltered.
    float lee = smoothstep(.40, .52, s.x) * smoothstep(2.6, 1.7, s.x) * smoothstep(.75, .45, abs(s.y)) * (1. - closed);
    h += dt * (1.1 - lee) * goes * (near - far) * smoothstep(.10, .02, abs(near - far));
    h += (textureLod(was, at, 1.5 - coarse).r - h) * min(1., dt * .05);
    // Long under way, as in the lee of the cover, it grows calm and dark.
    h -= dt * goes * .05 * (h + stands);

    // What runs in below the cover's edge would be drawn out into lines. While it can be seen through, the water there is
    // smooth, else folds of its own lie there, for when it leaves.
    float under = smoothstep(.485, .43, inner) * (1. - moving) * (1. - closed);
    if (under > 0. && seen > .5)
        h = mix(h, around(was, .16, time, 3. - coarse).r, under * .35);
    else if (under > 0.) // it comes out behind the cover as slowly as it was laid down there, or it would lie in ribs
        h = mix(h, folded(course(uv, below) * vec2(1., .8), .92), under * min(1., dt * 2.));
    // Low water is smooth and dark, a wave brings fresh folds up.
    float sinks = low(uv), rises = high(uv);
    h = mix(h, far, sinks * min(1., dt * .9));
    h -= dt * sinks * .10 * (h + stands);
    if (rises > 0.) {
        vec2 p = course(uv), curl = vec2(noise(p * 1.9 + 3.), noise(p * 1.9 + 40.)) - .5;
        h = mix(h, folded(p + curl * .8, 0.) * 1.15 + .02, rises * min(1., dt * 4.5));
    }
    float melt = moving * smoothstep(.10, .0, abs(inner - .5)) * (1. - closed);
    if (melt > 0.) h = mix(h, around(was, .045, time, max(0., 1.5 - coarse)).r, melt * .5);
    o = vec4(clamp(h, .012 - stands, .55 - stands), 0, 0, 1);
}
)glsl"
