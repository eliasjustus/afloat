#include "glass.h"
#include <cmath>

namespace {

const char *const vertex = R"(#version 300 es
precision highp float;
uniform vec2 size;
uniform vec4 place; // where the origin of what is drawn lies, how large one of it is, how it is turned
uniform vec4 reach; // from, to: of what is drawn
out vec2 uv, at;
void main()
{
    at = mix(reach.xy, reach.zw, vec2(gl_VertexID & 1, gl_VertexID >> 1));
    float c = cos(place.w), s = sin(place.w);
    vec2 p = place.xy + mat2(c, s, -s, c) * at * place.z;
    uv = p / size;
    gl_Position = vec4(uv.x * 2. - 1., 1. - uv.y * 2., 0, 1);
}
)";

const char *const both = R"glsl(
in vec2 uv, at;
out vec4 o;
uniform vec4 place;
uniform vec3 ink, accent;
uniform float unit, seen;
void over(inout vec4 under, vec3 c, float much) { under = under * (1. - much) + vec4(c, 1.) * much; }
vec3 toneAt(vec2 u) { vec2 T = sheet(u); return mix(texture(toneWas, T).rgb, texture(tone, T).rgb, change); }
// The river's own metal on a body that leans this way: it takes the same light, and what lies around it is seen in it.
vec3 molten(vec2 u, vec2 lean, vec2 lit, float mirrors, float least, float words)
{
    vec2 m = u + lean * mirrors / size;
    Look l = look(m);
    vec4 d = texture(colour, since(m));
    float bright = max(mix(l.light, l.soft, .5), least);
    vec2 n = lit + l.lean * .22 * (1. - words);
    n /= max(1., length(n) * 1.02);
    Look on = Look(bright, max(l.soft, least), n);
    vec3 c = metal(on, d, toneAt(m), words);
    // Polished: its blacks are black, its lights are sharp, and just before the rim it is dark once more.
    float g = lum(c), far = length(n), sharp = 1. - words;
    c *= mix(1., clamp(pow(g / .34, .85), .10, 2.1), sharp);
    c *= 1. - .62 * sharp * smoothstep(.60, .84, far) * (1. - smoothstep(.90, .985, far));
    float glint = exp(-pow((-n.y - .40 + .25 * n.x) / .085, 2.)) * smoothstep(.10, .40, bright);
    c += mix(vec3(1), c / max(lum(c), .05), .35) * glint * .42 * sharp;
    if (stock.a <= 0.) return c;
    // On light water it is silver: the paper's colour, but from nearly black to white.
    vec3 p = printed(on, d, words);
    float a = clamp(shine(n, 0.) * (.55 + .75 * bright) * .62, 0., 1.3);
    vec3 silver = mix(mix(p * p * .16, p * .92, smoothstep(.12, .62, a)), vec3(1), smoothstep(.62, 1.15, a) * .85 + glint * .5);
    silver *= 1. - .60 * smoothstep(.62, .86, far) * (1. - smoothstep(.91, .985, far));
    return mix(c, mix(p, clamp(silver, 0., 1.), sharp), stock.a);
}
)glsl";

// One long: its length. The base is at -.5, the lip ends at .46.
const char *const bottleText = R"glsl(
uniform vec4 state; // the stopper, the paper, lit, how far below its middle the water stands
uniform float paper, turned, time;
uniform vec2 water; // how it leans round it, how much it is stirred
float wide(float x)
{
    float r = mix(.142, .041, smoothstep(-.02, .20, x)); // one line from the shoulder to the neck
    r += .011 * smoothstep(.398, .408, x); // a flat collar
    float b = clamp((-.452 - x) / .048, 0., 1.);
    return r - .055 * (1. - sqrt(1. - b * b * .995));
}
float slope(float x) { float e = .004; return clamp((wide(x + e) - wide(x - e)) / (2. * e), -3., 3.); }
float rim(vec2 p) { float k = slope(p.x); return max((abs(p.y) - wide(p.x)) / sqrt(1. + k * k), max(p.x - .446, -.5 - p.x)); }
float box(vec2 p, vec2 h, float r) { vec2 q = abs(p) - h + r; return length(max(q, 0.)) + min(max(q.x, q.y), 0.) - r; }
// Which way a round body leans there: across it by how far out one is, along it by how it narrows.
vec3 round_(vec2 p)
{
    float r = max(wide(p.x), .004), h = clamp(p.y / r, -1., 1.), z = sqrt(max(1. - h * h, 0.)), k = slope(p.x);
    vec3 n = vec3(-k * z, h, z);
    n.x += smoothstep(.436, .446, p.x) * .8;
    return normalize(n);
}
// The river itself, its surface leaning further.
vec3 river(vec2 u, vec2 more)
{
    Look l = look(u);
    vec4 d = texture(colour, since(u));
    vec2 n = l.lean / sqrt(max(1. - dot(l.lean, l.lean), .01)) + more;
    l.lean = n / sqrt(1. + dot(n, n));
    l.light = mix(l.light, max(l.light, l.soft), min(1., length(more)));
    float words = texture(quiet, u).r;
    vec3 c = metal(l, d, toneAt(u + .02 * l.lean), words);
    return stock.a > 0. ? mix(c, printed(l, d, words), stock.a) : c;
}
// Light comes from the bottle's left as it stands.
vec3 shell(vec2 p, mat2 turn, float much) { vec3 n = round_(p); return molten(uv, turn * n.xy, n.xy, much * place.z, .24, 0.) * 1.15; }
void main()
{
    // Everything in lengths of the bottle, from its middle, upright as the view is.
    float c = cos(turned), s = sin(turned), level = state.w, wet = 1. - smoothstep(.45, .75, level);
    mat2 turn = mat2(c, s, -s, c);
    Look l = look(uv);
    vec2 w = waked(uv), bent = (l.lean * .6 + w / (1. + length(w)) * .8) * unit;
    vec2 v = at + bent / place.z, p = v * turn;
    o = vec4(0);

    // Where it goes into the water: seen a little from above, so that the line runs round it.
    float axis = level / min(s, -.2), r = wide(clamp(axis, -.45, .44)), x = at.x - c * axis;
    float ripples = .004 * sin(at.x * 34. + time * 1.7) + .010 * l.lean.y;
    float line = level + .30 * sqrt(max(r * r - x * x, 0.)) + ripples - water.x * x;
    float dry = mix(1., clamp(.5 + (line - at.y) * place.z, 0., 1.), wet);
    vec2 e = vec2(x, (at.y - level) / .30);
    float far = length(e), out_ = max(far - r, 0.);
    if (wet > 0.) {
        vec2 dir = e / max(far, 1e-3);
        float ring = cos(out_ * 62. - time * 4.2) * exp(-out_ * 7.) * smoothstep(0., .03, out_), climbs = exp(-out_ * 34.);
        vec3 c = river(uv, dir * (ring * (.30 + 1.1 * water.y) + climbs * 1.3));
        c *= 1. - .55 * exp(-out_ * 20.) * (1. - .5 * stock.a);
        over(o, c, wet * (1. - smoothstep(.22, .50, out_)));
        // It is mirrored in it, broken by the rings.
        float down = at.y - line;
        if (down > 0.) {
            vec2 m = vec2(at.x + (l.lean.x * .05 + .016 * sin(down * 58. - time * 3.4)) * min(1., down * 14.), line - down * 1.12);
            vec2 q = m * turn;
            float in2 = smoothstep(.008, -.008, rim(q));
            over(o, shell(q, turn, .30) * mix(.62, .85, stock.a), in2 * wet * .22 * exp(-down * 9.));
            // What is sunk of it lies under a skin of the river, which goes over it and closes further down.
            vec2 b = vec2(at.x + (l.lean.x * .03 + .007 * sin(down * 44. - time * 2.2)) * min(1., down * 10.), at.y) * turn;
            float body = smoothstep(.014, -.022, rim(b)), skin = wet * exp(-down * 1.9);
            vec2 n = turn * round_(b).xy;
            over(o, mix(river(uv, n * .9), shell(b, turn, .30), .58) * mix(.70, .90, stock.a), body * skin * .95);
        }
    }

    // The paper, on its way out: behind the neck's rim.
    float in_ = clamp(.5 - rim(p) * place.z, 0., 1.);
    if (paper > .5 && state.y > 0.) {
        vec2 q = p - vec2(mix(-.17, .73, state.y), 0.);
        float k = clamp(.5 - max(abs(q.x) - .200, abs(q.y) - .031) * place.z, 0., 1.), h = clamp(q.y / .031, -1., 1.);
        over(o, molten(uv, turn * vec2(0, h * .96), vec2(0, h * .96), .10 * place.z, .55, 0.) * 1.3, k * step(.40, p.x));
    }
    over(o, shell(p, turn, .42) * (1. + .30 * state.z), in_ * dry);

    // The stopper, in it or beside it.
    float tilt = -.8 * smoothstep(.35, 1., state.x);
    vec2 off = vec2(.12, 0.) * smoothstep(0., .5, state.x) + vec2(-.06, -.125) * smoothstep(.35, 1., state.x), half_ = vec2(.046, .033);
    vec2 q = p - vec2(.436, 0) - off;
    q = mat2(cos(tilt), -sin(tilt), sin(tilt), cos(tilt)) * q;
    vec2 m = vec2(.75 * smoothstep(half_.x - .012, half_.x, q.x), clamp(q.y / half_.y, -1., 1.) * .97);
    m /= max(1., length(m));
    over(o, molten(uv, turn * m, m, .2 * place.z, .30, 0.) * 1.2, clamp(.5 - box(q, half_, .008) * place.z, 0., 1.) * (1. - in_ * (1. - state.x)));
    o *= clamp(seen, 0., 1.);
}
)glsl";

// In pixels, from the middle of its upper edge: a thin sheet of the river's metal, calm enough to write on.
const char *const paperText = R"glsl(
uniform vec4 page; // its width, how far it is unrolled, the roll's thickness
float flatly(vec4 g) { return clamp((g.y - g.z) / (4. * g.z), 0., 1.); }
void main()
{
    Look l = look(uv);
    vec2 w = waked(uv), p = at + (l.lean * 2. + w / (1. + length(w)) * 4.) * unit;
    float half_ = page.x * .5 + flatly(page) * unit * (3.5 * sin(p.y / unit * .013 + 1.) + 2. * sin(p.y / unit * .031 + (p.x < 0. ? 0. : 2.))), r = page.z * .5, end = page.y - r, flat_ = clamp((page.y - page.z) / (4. * page.z), 0., 1.);
    p.y -= flat_ * unit * (2.5 * sin(p.x / unit * .011 + 2.) + 1.5 * sin(p.x / unit * .027));
    float inX = abs(p.x) - half_, up_ = length(max(vec2(inX, -p.y) + 7. * unit, 0.)) - 7. * unit, sheet_ = max(max(max(inX, -p.y), up_), p.y - end), roll = max(inX - .5 * unit, abs(p.y - end) - r);
    float on = clamp(.5 - sheet_, 0., 1.) * step(.001, flat_), rolled = clamp(.5 - roll, 0., 1.), out_ = max(min(sheet_, roll), 0.);
    o = vec4(0, 0, 0, .55 * exp(-out_ / (18. * unit)) * (1. - .6 * stock.a) * smoothstep(-8. * unit, 14. * unit, p.y));

    // It isn't quite flat: it was rolled, and the light goes over it in long soft bands.
    float v = p.y / max(page.y, 1.), y = p.x / page.x;
    float curls = exp(-max(p.y, 0.) / (20. * unit));
    vec2 lean = vec2(.10 * sin(y * 4. + v * 2.), -.20 + .34 * sin(v * 4.2 + y * 1.3 + 2.4 * l.soft)) + l.lean * .10;
    lean.y = mix(lean.y, .55, curls * .7);
    // Its middle is calm, for the words; towards its rim it is as bright as the river, and bends down there.
    float in_ = max(-max(inX, -p.y), 0.) / unit, rimmed = exp(-in_ / 11.), near = exp(-in_ / 5.);
    lean += vec2(sign(p.x) * step(-p.y, inX), -step(inX, -p.y)) * near * .8;
    vec3 c = molten(uv, lean, lean, 60. * unit, .26, .72 * (1. - rimmed));
    float g = lum(c), most = mix(.135 + .45 * rimmed, 1., stock.a);
    c *= min(1., (most + .25 * max(g - most, 0.)) / max(g, 1e-3)); // never so light that words are lost on it
    c = mix(c, c * .8 + accent * .03 + .012, 1. - stock.a);
    c *= 1. - .55 * exp(-max(end - r - p.y, 0.) / (10. * unit));
    over(o, c, on);

    float h = clamp((p.y - end) / r, -1., 1.);
    vec3 k = molten(uv, vec2(l.lean.x * .2, h * .97), vec2(l.lean.x * .2, h * .97), 60. * unit, .24, 0.);
    over(o, k, rolled);
    o *= seen;
}
)glsl";

} // namespace

std::string Glass::open()
{
    std::string wrong = bottle_.make(vertex, world::World::fragment(std::string(both) + bottleText));
    if (wrong.empty())
        wrong = paper_.make(vertex, world::World::fragment(std::string(both) + paperText));
    glGenVertexArrays(1, &points_);
    return wrong;
}

void Glass::close()
{
    glUseProgram(0);
    bottle_.drop();
    paper_.drop();
    glDeleteVertexArrays(1, &points_);
    points_ = 0;
}

void Glass::begin(world::World &world, world::Program &p, float seen, const world::Colour &ink, const world::Colour &accent, float unit)
{
    glBindVertexArray(points_);
    glEnable(GL_BLEND);
    glBlendFunc(GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
    world.share(p);
    glUniform3f(p["ink"], ink[0], ink[1], ink[2]);
    glUniform3f(p["accent"], accent[0], accent[1], accent[2]);
    glUniform1f(p["unit"], unit);
    glUniform1f(p["seen"], seen);
}

void Glass::end()
{
    glDrawArrays(GL_TRIANGLE_STRIP, 0, 4);
    glDisable(GL_BLEND);
    glBindVertexArray(0);
}

void Glass::paint(world::World &world, const Bottle &b, const world::Colour &ink, const world::Colour &accent, float unit, double time)
{
    if (b.seen <= .004f || b.along <= 1)
        return;
    begin(world, bottle_, b.seen, ink, accent, unit);
    glUniform4f(bottle_["place"], b.x, b.y, b.along, 0);
    glUniform4f(bottle_["reach"], -1, -1, 1, 1);
    glUniform4f(bottle_["state"], b.cork, b.slides, b.lit, b.water);
    glUniform1f(bottle_["turned"], b.turn);
    glUniform2f(bottle_["water"], b.slope, b.stirs);
    glUniform1f(bottle_["time"], float(std::fmod(time, 62.8318530718 * 5)));
    glUniform1f(bottle_["paper"], b.paper ? 1 : 0);
    end();
}

void Glass::paint(world::World &world, const Paper &s, const world::Colour &ink, const world::Colour &accent, float unit)
{
    if (s.seen <= .004f || s.w <= 1)
        return;
    begin(world, paper_, s.seen, ink, accent, unit);
    const float edge = 60 * unit;
    glUniform4f(paper_["place"], s.x, s.y, 1, s.turn);
    glUniform4f(paper_["reach"], -s.w / 2 - edge, -edge, s.w / 2 + edge, s.h + edge);
    glUniform4f(paper_["page"], s.w, s.h, s.roll, 0);
    end();
}
