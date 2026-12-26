R"glsl(
// The folds, stirred into the river itself: what comes out of the cover and in over the banks is carried by the water and
// stays in it, like colour on a marbler's bath, until it leaves the view.
uniform sampler2D was, flow, plate;
uniform vec2 bank_; // how far the folds that come in over the banks have gone by
uniform vec2 fed;   // the thread that has come out of the cover: where its bends are, and where it is read
uniform float dt, time, run, pool, pour, rate, fresh, calm, moving, closed;

void main()
{
    vec2 per = art.z / size, s = covers(uv), v = texture(flow, uv).zw, bed = texture(flow, uv).xy;
    vec2 mid = uv - v * per * dt * .5;
    v = texture(flow, mid).zw;
    vec2 at = uv - v * per * dt;
    float h = cubic(was, at).r, inner = max(abs(s.x), abs(s.y));

    // In over the banks.
    vec2 inward = vec2(uv.x < .5 ? bed.x : -bed.x, uv.y < .5 ? bed.y : -bed.y), rim = min(uv, 1. - uv) / per;
    float band = max(smoothstep(.10, .0, rim.x) * smoothstep(-.05, .15, inward.x), smoothstep(.10, .0, rim.y) * smoothstep(-.05, .15, inward.y));
    vec2 look = sheet(uv) - bank_;
    float bank = texture(plate, look).r;
    h = mix(h, bank, max(min(1., dt * 6. * band * min(1., run * 40.)), fresh));

    // Out of the cover: whatever was under it a step ago has come over its rim since, at one place and one moment. Taking
    // both exactly keeps the threads whole, however fast they come.
    vec2 b = covers(at), rimAt = s;
    float ago = 0., src = 0.;
    if (inner < .5) {
        src = step(.40, inner) * (1. - moving);
    } else {
        float k = over(b, s);
        if (k >= 0.) { rimAt = b + (s - b) * k; ago = dt * (1. - k); src = 1. - moving; }
    }
    if (src > 0.) {
        // The same on both sides of every corner, or each step leaves a tooth there.
        float a = abs(side(rimAt) - 2.), t = .35 * sin(side(rimAt) * 1.5708) - rate * ago * .8;
        // Where the water leaves slowly its folds would be pressed into ribs: there they are read softer.
        float tight = rate / 1.5 * 430. * (1. - .4 * calm) / (length(v) * art.z / size.x * vec2(textureSize(was, 0)).x + 1.);
        float level = clamp(log2(tight * 14.), 0., 4.);
        vec2 thread = vec2(a * .33 * (1. - .4 * calm) + .04 * sin((fed.x + t) * 3.), .2 + (fed.y + t) * .35 * (1. - .4 * calm));
        float l = mix(softly(plate, thread, floor(level)).r, softly(plate, thread, min(4., floor(level) + 1.)).r, fract(level));
        l = l * (.75 + .8 * noise(vec2(a * mix(9., 5., calm), (time - ago) * .35))) * (1. + .7 * pour) + pour * .03;
        h = mix(h, l, src * min(1., run * 40.) * (1. - .9 * pool));
    }

    // Being carried takes contrast away, this gives some back.
    float near = textureLod(was, at, 2.5 - coarse).r, wide = textureLod(was, at, 5. - coarse).r, fine = texture(plate, look).r - textureLod(plate, look, 3.5).r;
    h += (wide - h) * dt * .01 + fine * dt * .15 * min(1., run * 25.) * smoothstep(.05, .0, abs(near - wide));

    // Under the cover it grows together from all sides, and so it does behind a cover that moves away.
    float under = smoothstep(.47, .38, inner) * (1. - moving) * (1. - closed);
    if (under > 0.) h = mix(h, around(was, .16, time, 3. - coarse).r + (bank - textureLod(plate, look, 3.5).r) * .8, under * .35);
    float melt = moving * smoothstep(.10, .0, abs(inner - .5));
    if (melt > 0.) h = mix(h, around(was, .045, time, max(0., 1.5 - coarse)).r, melt * .5);
    o = vec4(clamp(h, .012, .55), 0, 0, 1);
}
)glsl"
