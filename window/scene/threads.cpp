#include "threads.h"
#include <cmath>

namespace {

constexpr int strands = 4, steps = 64, numbers = 14;

const char *const vertex = R"(#version 300 es
precision highp float;
uniform vec2 size;
uniform float s, time;
layout(location = 0) in vec4 from;
layout(location = 1) in vec4 to;
layout(location = 2) in vec4 how; // lit, pulse, shown, seed
layout(location = 3) in vec2 more; // frays, grown
out vec2 uv;
out float t, across;
flat out vec4 state;
flat out float half_, strand, long_;
vec2 way(float t, float k)
{
    float all = t;
    t *= more.y;
    float u = 1. - t;
    vec2 p = u * u * u * from.xy + 3. * u * u * t * from.zw + 3. * u * t * t * to.xy + t * t * t * to.zw;
    float b = sin(3.14159 * t) * min(1., distance(from.xy, to.zw) / s / 340.), w = how.w;
    p.y += s * b * (7. * sin(t * 6.3 - time * .55 + w * 2.1) + 3.5 * sin(t * 13. - time * .8 + w * 4.7));
    p.y += s * b * (k - 1.5) * (3.4 + 2.4 * how.x) * sin(t * 8. + w * 3. - time * .35 + k * .75) * 1.5; // its strands twist round each other
    float open = abs(more.x) * smoothstep(.45, 1., more.x < 0. ? 1. - all : all) * s; // and part where it frays
    p += open * vec2((k - 1.5) * 9. + 4. * sin(time * .7 + k * 2. + w), 5. * sin(time * .55 + k * 1.4 + w * 3.) + (mod(k, 2.) - .5) * 7.);
    return p;
}
void main()
{
    float k = float(gl_InstanceID % 4);
    t = float(gl_VertexID >> 1) / 63.;
    vec2 p = way(t, k), d = way(min(t + .008, 1.008), k) - way(t - .008, k), n = normalize(vec2(-d.y, d.x) + 1e-6);
    half_ = s * (.55 + .35 * how.x) + 1.;
    across = (float(gl_VertexID & 1) * 2. - 1.) * half_;
    p += n * across;
    uv = p / size;
    state = how;
    strand = k;
    long_ = distance(from.xy, to.zw) / s;
    gl_Position = vec4(uv.x * 2. - 1., 1. - uv.y * 2., 0, 1);
}
)";

const char *const fragment = R"glsl(
in vec2 uv;
in float t, across;
flat in vec4 state;
flat in float half_, strand, long_;
out vec4 o;
uniform vec3 inkA, inkC, press;
uniform float day;
void main()
{
    Look l = look(uv);
    vec3 c = mix(mix(inkA, inkC, .5 + .5 * sin(strand * 1.7 + t * 5. + state.w)), vec3(1., .965, .9), .10 + .30 * state.x);
    c *= .55 + .55 * l.light + .5 * state.x;
    float d = (t - state.y) * long_, run = state.y < -.5 ? 0. : exp(-d * d / 900.) + .35 * exp(-max(-d, 0.) / 90.) * step(d, 0.);
    c = mix(c, vec3(1., .97, .92), min(1., run));
    if (day != 0.) c = mix(c, min(press * (.9 + (day < 0. ? .3 : -.3) * state.x), 1.), abs(day));
    float k = clamp(half_ - abs(across), 0., 1.) * (.50 + .14 * step(abs(strand - 1.5), 1.) + .42 * state.x + run * .6);
    k *= smoothstep(0., .05, t) * (1. - smoothstep(.95, 1., t)) * state.z;
    o = vec4(c, 1.) * clamp(k, 0., 1.);
}
)glsl";

} // namespace

std::string Threads::open()
{
    if (std::string wrong = program_.make(vertex, world::World::fragment(fragment)); !wrong.empty())
        return wrong;
    glGenVertexArrays(1, &points_);
    glBindVertexArray(points_);
    glGenBuffers(1, &buffer_);
    glBindBuffer(GL_ARRAY_BUFFER, buffer_);
    for (GLuint i = 0; i < 4; ++i) {
        glEnableVertexAttribArray(i);
        glVertexAttribPointer(i, i < 3 ? 4 : 2, GL_FLOAT, GL_FALSE, numbers * sizeof(float), reinterpret_cast<const void *>(size_t(i) * 4 * sizeof(float)));
        glVertexAttribDivisor(i, strands);
    }
    glBindVertexArray(0);
    return {};
}

void Threads::close()
{
    glUseProgram(0);
    program_.drop();
    glDeleteBuffers(1, &buffer_);
    glDeleteVertexArrays(1, &points_);
    buffer_ = points_ = 0;
}

void Threads::advance(double dt, std::vector<Thread> all, const Look &look)
{
    time_ = std::fmod(time_ + dt, 2000);
    all_ = std::move(all);
    look_ = look;
}

void Threads::paint(world::World &world)
{
    if (all_.empty())
        return;
    std::vector<float> v;
    v.reserve(all_.size() * numbers);
    for (const Thread &t : all_) {
        v.insert(v.end(), t.way.begin(), t.way.end());
        v.insert(v.end(), {t.lit, t.pulse, t.show, t.seed, t.frays, t.grown});
    }
    glEnable(GL_BLEND);
    glBlendFunc(GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
    glBindVertexArray(points_);
    world.share(program_);
    glBindBuffer(GL_ARRAY_BUFFER, buffer_);
    glBufferData(GL_ARRAY_BUFFER, GLsizeiptr(v.size() * sizeof(float)), v.data(), GL_STREAM_DRAW);
    glUniform1f(program_["s"], look_.scale);
    glUniform1f(program_["time"], float(time_));
    glUniform1f(program_["day"], look_.day);
    glUniform3fv(program_["inkA"], 1, look_.lit.data());
    glUniform3fv(program_["inkC"], 1, look_.other.data());
    glUniform3fv(program_["press"], 1, look_.ink.data());
    glDrawArraysInstanced(GL_TRIANGLE_STRIP, 0, steps * 2, GLsizei(all_.size() * strands));
    glDisable(GL_BLEND);
    glBindVertexArray(0);
}
