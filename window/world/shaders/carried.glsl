R"glsl(
// For what the water carries along: a sharp reading, the way back over the cover's rim, and the places along it.
in vec2 uv;
out vec4 o;

vec4 cubic(sampler2D t, vec2 u)
{
    vec2 n = vec2(textureSize(t, 0)), p = u * n - .5, f = fract(p), i = floor(p) + .5;
    vec2 a = f * (-.5 + f * (1. - .5 * f)), b = 1. + f * f * (-2.5 + 1.5 * f), c = f * (.5 + f * (2. - 1.5 * f)), d = f * f * (-.5 + .5 * f);
    vec2 m = b + c, g = c / m;
    vec4 r = texture(t, (i + g) / n) * m.x * m.y + texture(t, (i + vec2(-1., g.y)) / n) * a.x * m.y + texture(t, (i + vec2(2., g.y)) / n) * d.x * m.y
           + texture(t, (i + vec2(g.x, -1.)) / n) * m.x * a.y + texture(t, (i + vec2(g.x, 2.)) / n) * m.x * d.y;
    return r / (m.x * m.y + (a.x + d.x) * m.y + m.x * (a.y + d.y));
}
// Where the way from b to s, which lies outside the cover, last came over its rim, as a part of the way. -1: it never touched it.
float over(vec2 b, vec2 s)
{
    vec2 d = s - b;
    d += vec2(d.x < 0. ? -1e-6 : 1e-6, d.y < 0. ? -1e-6 : 1e-6);
    vec2 p = (-.5 - b) / d, q = (.5 - b) / d, lo = min(p, q), hi = max(p, q);
    float in_ = max(lo.x, lo.y), out_ = min(hi.x, hi.y);
    return out_ > max(in_, 0.) && out_ <= 1. && in_ < 1. ? out_ : -1.;
}
// A place on the rim: 0 to 4, clockwise from the upper right corner.
float side(vec2 s)
{
    vec2 r = s / max(max(abs(s.x), abs(s.y)), 1e-3) * .5;
    return abs(r.x) > abs(r.y) ? (r.x > 0. ? r.y + .5 : 2.5 - r.y) : (r.y > 0. ? 1.5 - r.x : 3.5 + r.x);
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
