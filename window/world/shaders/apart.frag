R"glsl(
// What a stirring changed all at once: the picture just before it, gone on with the current till then, and then that without
// the one after it. See since in light.glsl.
in vec2 uv;
layout(location = 0) out vec4 o;
layout(location = 1) out vec4 oInk;
uniform sampler2D past, pastInk;
uniform float after;

void main()
{
    vec2 u = since(uv);
    vec4 k = texture(slopes, u), l = vec4(vec2((softly(bath, u, 0.).r + stands) * 1.25 - .25 * k.w, k.z) * lifts(u), k.xy), d = texture(colour, u);
    o = after > .5 ? texture(past, uv) - l : l;
    oInk = after > .5 ? texture(pastInk, uv) - d : d;
}
)glsl"
