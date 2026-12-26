R"glsl(
// Which way the folds lean, how light it is around them, and a softer picture of them. Worked out once for each stirring.
// The broad slope is read with a spline: with straight lines between its points it would be the same all over each of
// them, which the light shows as squares and beads.
in vec2 uv;
out vec4 o;
uniform sampler2D bath;

float fine(vec2 u) { return textureLod(bath, u, max(0., 1. - coarse)).r; }
float broad(vec2 u) { return softly(bath, u, 3. - coarse).r; }
void main()
{
    vec2 e = 5. * art.z / 732. / size, x = vec2(e.x, 0), y = vec2(0, e.y);
    vec4 b = vec4(broad(uv + x), broad(uv - x), broad(uv + y), broad(uv - y));
    vec2 g = (.62 * vec2(fine(uv + x) - fine(uv - x), fine(uv + y) - fine(uv - y)) + 1.5 * (b.xz - b.yw)) * 15.;
    o = vec4(g / sqrt(1. + dot(g, g)), dot(b, vec4(.25)), textureLod(bath, uv, max(0., 1.6 - coarse)).r);
}
)glsl"
