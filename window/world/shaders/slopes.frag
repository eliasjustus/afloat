R"glsl(
// Which way the folds lean, how light it is around them, and a softer picture of them. Worked out once for each stirring.
// The broad slope is read with a spline: with straight lines between its points it would be the same all over each of
// them, which the light shows as squares and beads.
in vec2 uv;
out vec4 o;
uniform sampler2D bath, flow;

float fine(vec2 u) { return softly(bath, u, 0.).r; }
float broad(vec2 u) { return softly(bath, u, 3. - coarse).r; }
float rise(vec2 u) { float a = softly(flow, u, 0.).x * 12. / 2.2; return 2.2 * a / sqrt(1. + a * a); }
void main()
{
    vec2 e = 5. * measure / 732. / size, x = vec2(e.x, 0), y = vec2(0, e.y);
    vec4 b = vec4(broad(uv + x), broad(uv - x), broad(uv + y), broad(uv - y));
    vec2 g = (.96 * (1. + .35 * coarse) * vec2(fine(uv + x) - fine(uv - x), fine(uv + y) - fine(uv - y)) + 1.52 * (b.xz - b.yw)) * 15.;
    // It leans with the water's level too.
    vec2 q = 14. / size;
    g += .25 * vec2(rise(uv + vec2(q.x, 0)) - rise(uv - vec2(q.x, 0)), rise(uv + vec2(0, q.y)) - rise(uv - vec2(0, q.y))) * measure / 28.;
    o = vec4(g / sqrt(1. + dot(g, g)), dot(b, vec4(.25)) + stands, textureLod(bath, uv, max(0., 1.6 - coarse)).r + stands);
}
)glsl"
