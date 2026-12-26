R"glsl(
// The river is coarse. Read smoothly, or its cells comb the folds.
in vec2 uv;
out vec4 o;
uniform sampler2D flow;

void main() { o = softly(flow, uv, 0.); }
)glsl"
