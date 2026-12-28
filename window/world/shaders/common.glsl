R"glsl(#version 300 es
precision highp float;
precision highp sampler2DArray;

uniform vec4 art;    // the cover in pixels: its middle, width and height
uniform vec2 size;   // of the view, in pixels
uniform float measure;  // what the river measures by, in pixels: as wide as a cover is where the song is alone
uniform float span;  // how many usual windows wide the view is
uniform float coarse; // how many times the river's pictures are halved, where a computer can't keep up

vec2 covers(vec2 u) { return (u * size - art.xy) / art.z; } // a place seen from the cover's middle, in covers
float ease(float t) { t = clamp(t, 0., 1.); return t * t * (3. - 2. * t); }
float lum(vec3 c) { return dot(c, vec3(.25, .63, .12)); }
float hash(vec2 p) { p = fract(p * vec2(123.34, 456.21)); p += dot(p, p + 45.32); return fract(p.x * p.y); }
float noise(vec2 p)
{
    vec2 i = floor(p), f = fract(p);
    f = f * f * (3. - 2. * f);
    vec4 q = mod(vec4(i, i + 1.), 256.); // it comes round, so that what grows with time can start again
    return mix(mix(hash(q.xy), hash(q.zy), f.x), mix(hash(q.xw), hash(q.zw), f.x), f.y);
}
// The folds are kept as what they stand above or below this. Cards cut off what a small number can't hold, always towards 0:
// sixty times a second that would let the river run dry.
const float stands = .14;

// The window shows the middle of the river, half as wide and as high as all of it.
uniform float windowed;
vec2 riverAt(vec2 u) { return mix(u, .25 + .5 * u, windowed); }
// A picture of the folds covers more than the view, and goes on as its mirror image.
vec2 sheet(vec2 u) { u.x *= max(span, 1.); return (u + vec2(.2, .3)) / vec2(1.4, 1.6); }

// The four weights and places of a smooth reading (a B-spline) with four looks instead of sixteen.
struct Spline { vec2 g0, g1, h0, h1; };
Spline spline(vec2 u, vec2 n)
{
    vec2 p = u * n - .5, f = fract(p), i = floor(p) + .5, a = 1. - f;
    vec2 w0 = a * a * a / 6., w1 = 2. / 3. - f * f * (2. - f) * .5, w2 = 2. / 3. - a * a * (2. - a) * .5, w3 = f * f * f / 6.;
    vec2 g0 = w0 + w1, g1 = w2 + w3;
    return Spline(g0, g1, (i - 1. + w1 / g0) / n, (i + 1. + w3 / g1) / n);
}
vec4 softly(sampler2D t, vec2 u, float level)
{
    Spline s = spline(u, vec2(textureSize(t, int(level))));
    return (textureLod(t, s.h0, level) * s.g0.x + textureLod(t, vec2(s.h1.x, s.h0.y), level) * s.g1.x) * s.g0.y
         + (textureLod(t, vec2(s.h0.x, s.h1.y), level) * s.g0.x + textureLod(t, s.h1, level) * s.g1.x) * s.g1.y;
}
)glsl"
