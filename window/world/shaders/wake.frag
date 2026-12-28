R"glsl(
// Waves on the river: from a hand drawn over it, from what falls in, and before a bar that is pulled. How high the water stands now and a step ago.
in vec2 uv;
out vec4 o;
uniform sampler2D was, flow;
uniform vec4 hand;  // its way in this step
uniform vec3 drop;  // where, and how hard
uniform float press, dt, stiff, time;
uniform float roam;     // how much further they run
uniform sampler2D prow; // see Prow; where it stands is told from the hand, in covers
uniform vec4 pulled;    // whether there is one, whether it lies, where it stands at the hand in covers, where on it the hand is in pixels
uniform float heap;     // how many pixels a cover is to it

void main()
{
    vec2 px = 1. / vec2(textureSize(was, 0)), at = uv - texture(flow, riverAt(uv)).zw * measure / size * dt, c = texture(was, at).rg;
    vec2 n = texture(was, at + vec2(px.x, 0)).rg + texture(was, at - vec2(px.x, 0)).rg + texture(was, at + vec2(0, px.y)).rg + texture(was, at - vec2(0, px.y)).rg;
    float h = c.r + (c.r - c.g) * mix(.988, .9945, roam) + (n.x - 4. * c.r) * stiff;
    h += roam * .055 * (n.x - n.y - 4. * (c.r - c.g)); // a high wave is thick water: its ridge stays round
    h *= mix(.9985, .9990, roam);
    // The hand rests at every place of its way for as long as it takes to pass: no joints, and a quick one presses less.
    vec2 p = uv * size, a = hand.xy, d = hand.zw - a;
    float R = max(art.z * .026, 2. * size.x * px.x), L = length(d);
    vec2 along = L > 1e-3 ? d / L : vec2(1, 0);
    L = max(L, R * .05);
    R *= 1. + .9 * min(1., L / (4. * R));
    float x = dot(p - a, along) / R, y = dot(p - a, vec2(-along.y, along.x)) / R, l = L / R;
    h -= press * exp(-y * y) * .886 / l * (tanh(1.2 * x) - tanh(1.2 * (x - l))) * (1. + .10 * min(l, 8.));
    if (pulled.x > .5) { // it heaps the water up before it, in lumps; where it breaks it falls apart
        bool lies = pulled.y > .5;
        vec2 v = uv * size / heap;
        float N = 96., wide = (lies ? size.x : size.y) / heap, C = lies ? v.x : v.y, u = (C / wide * (N - 1.) + .5) / N;
        vec4 a = texture(prow, vec2(u, .25)), b = texture(prow, vec2(u, .75));
        float bend = .10 * (noise(vec2(C * 3.1, time * .45)) - .5) + .07 * (noise(vec2(C * 7.7 + 40., time * .8)) - .5);
        float before = ((lies ? v.y : v.x) - a.x - pulled.z + bend) * (a.z < 0. ? -1. : 1.), w = .040 + .030 * a.w;
        float lump = .30 + 1.4 * noise(vec2(C * 4.3 + 9., time * .6)) * noise(vec2(C * 1.7, time * .35 + 5.)) * 2.;
        float off = (C - pulled.w / heap) / .30;
        lump *= 1. + 1.3 * exp(-off * off);
        float f = (before - w * .8) / w, g = (before + .02) / .075, room = 1. / (1. + 3. * c.r * c.r);
        h += dt * a.y * a.w * min(abs(a.z), 2.) * 26. * lump * exp(-f * f) * room * (1. - smoothstep(.5, 1.5, c.r));
        h += dt * b.x * 95. * room * (noise(vec2(C * 7., time * 3.)) + .5 * noise(vec2(C * 19., 7.)) - .55) * exp(-g * g);
    }
    float q = length(p - drop.xy) / (art.z * .030);
    h -= drop.z * exp(-q * q) * (1. - q * q);
    vec2 e = min(uv, 1. - uv) * size / (art.z * .05); // nothing comes back from the edges
    h *= smoothstep(0., 1., min(1., min(e.x, e.y) + .85));
    o = vec4(clamp(h, -2. - 2. * roam, 2. + 2. * roam), c.r, 0, 1);
}
)glsl"
