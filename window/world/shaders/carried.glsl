R"glsl(
// For what the water carries along: a sharp reading, and what the river brings.
in vec2 uv;
out vec4 o;
uniform sampler2D was, flow;
// How far it has come, in covers, and how fast it does. It starts again after 25600, where every noise and mirror here does:
// their scales along it have two decimals.
uniform float gone, comes, below; // below: how far it has come under the cover, where it runs slowly

vec4 cubic(sampler2D t, vec2 u)
{
    vec2 n = vec2(textureSize(t, 0)), p = u * n - .5, f = fract(p), i = floor(p) + .5;
    vec2 a = f * (-.5 + f * (1. - .5 * f)), b = 1. + f * f * (-2.5 + 1.5 * f), c = f * (.5 + f * (2. - 1.5 * f)), d = f * f * (-.5 + .5 * f);
    vec2 m = b + c, g = c / m;
    vec4 r = texture(t, (i + g) / n) * m.x * m.y + texture(t, (i + vec2(-1., g.y)) / n) * a.x * m.y + texture(t, (i + vec2(2., g.y)) / n) * d.x * m.y
           + texture(t, (i + vec2(g.x, -1.)) / n) * m.x * a.y + texture(t, (i + vec2(g.x, 2.)) / n) * m.x * d.y;
    return r / (m.x * m.y + (a.x + d.x) * m.y + m.x * (a.y + d.y));
}
// What the river brings along from far upstream: long streaks, before anything has touched them.
vec2 course(vec2 u, float way)
{
    vec2 p = (u - .5) * size / measure;
    p.x -= way;
    p.y += .16 * (noise(p * vec2(.62, .9) + vec2(7., 3.)) - .5) + .06 * (noise(p * vec2(1.5, 2.3) + 4.) - .5);
    return p;
}
// The river's level is the current's first value: 0 as usual. How far low water is that before a drop, high water a wave's.
float low(vec2 u) { return smoothstep(.05, .35, -texture(flow, u).x); }
float high(vec2 u) { return smoothstep(.08, .40, texture(flow, u).x); }
vec2 course(vec2 u) { return course(u, gone); }
float upstream(vec2 u) // 1: that far up, or at the river's other ends
{
    vec2 at = u * size / measure, e = min(u, 1. - u) * size / measure;
    return max(1. - smoothstep(.25, .75, at.x), 1. - smoothstep(.0, .12, min(e.x, e.y)));
}
// Where the water here was so many covers ago, as the current is now.
vec2 before(vec2 u, float covers, int steps)
{
    float dt = covers / float(steps) / comes;
    for (int i = 0; i < steps; i++) {
        vec2 v = textureLod(flow, u, 0.).zw * measure / size * dt;
        u -= u.x < .02 ? vec2(comes * dt * measure / size.x, 0) : textureLod(flow, u - v * .5, 0.).zw * measure / size * dt;
    }
    return u;
}
// The mean around a place, turned a little each time, so that no pattern stays.
vec4 around(sampler2D t, float far, float turn, float level)
{
    vec4 m = vec4(0);
    for (int i = 0; i < 8; i++) {
        float a = float(i) * .7853982 + turn;
        m += textureLod(t, uv + vec2(cos(a), sin(a)) * far * art.z / size, level);
    }
    return m * .125;
}
)glsl"
