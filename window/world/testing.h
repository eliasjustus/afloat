#pragma once
// For tests: a graphics card without a window, invented covers, and what was drawn.
#include "world.h"
#include <EGL/egl.h>
#include <EGL/eglext.h>
#include <algorithm>
#include <array>
#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <functional>

using namespace world;

namespace {

int failed = 0;

void check(bool good, const std::string &what)
{
    if (!good) {
        std::printf("  FAIL %s\n", what.c_str());
        ++failed;
    }
}

bool card()
{
    const auto devices = reinterpret_cast<PFNEGLQUERYDEVICESEXTPROC>(eglGetProcAddress("eglQueryDevicesEXT"));
    EGLDeviceEXT list[8];
    EGLint n = 0;
    if (!devices || !devices(8, list, &n))
        return false;
    for (int i = 0; i < n; ++i) {
        const EGLDisplay d = eglGetPlatformDisplay(EGL_PLATFORM_DEVICE_EXT, list[i], nullptr);
        if (d == EGL_NO_DISPLAY || !eglInitialize(d, nullptr, nullptr))
            continue;
        eglBindAPI(EGL_OPENGL_ES_API);
        const EGLint want[] = {EGL_SURFACE_TYPE, EGL_PBUFFER_BIT, EGL_RENDERABLE_TYPE, EGL_OPENGL_ES3_BIT, EGL_NONE}, three[] = {EGL_CONTEXT_MAJOR_VERSION, 3, EGL_NONE};
        EGLConfig config;
        EGLint some = 0;
        if (!eglChooseConfig(d, want, &config, 1, &some) || !some)
            continue;
        const EGLContext c = eglCreateContext(d, config, EGL_NO_CONTEXT, three);
        if (c != EGL_NO_CONTEXT && eglMakeCurrent(d, EGL_NO_SURFACE, EGL_NO_SURFACE, c))
            return true;
    }
    return false;
}

std::shared_ptr<Cover> cover(int side, std::function<std::array<float, 3>(float, float)> colour)
{
    auto c = std::make_shared<Cover>();
    c->side = side;
    for (int y = 0; y < side; ++y)
        for (int x = 0; x < side; ++x) {
            const auto [r, g, b] = colour(float(x) / side, float(y) / side);
            c->r.push_back(r);
            c->g.push_back(g);
            c->b.push_back(b);
        }
    return c;
}

[[maybe_unused]] std::shared_ptr<Cover> sunset()
{
    return cover(256, [](float x, float y) {
        const float n = noise(x * 5, y * 7) * .6f + noise(x * 23, y * 19) * .4f;
        return std::array{std::min(1.f, .9f * n + .3f * y), .55f * n * (1 - .6f * y), .25f + .5f * n * y};
    });
}

struct Picture {
    int w = 0, h = 0;
    std::vector<uint8_t> px;
    int at(int x, int y, int i) const { return px[(size_t(h - 1 - y) * w + x) * 4 + i]; }
    double light() const { double s = 0; for (uint8_t v : px) s += v; return s / px.size() - 255 / 4.; }
    double edges() const // how much there is to see
    {
        double s = 0;
        for (int y = 0; y < h; ++y)
            for (int x = 1; x < w; ++x)
                s += std::abs(at(x, y, 1) - at(x - 1, y, 1));
        return s / (w * h);
    }
};

[[maybe_unused]] double apart(const Picture &a, const Picture &b)
{
    double s = 0;
    for (size_t i = 0; i < a.px.size(); ++i)
        s += std::abs(a.px[i] - b.px[i]);
    return s / a.px.size();
}

Picture picture(int wide, int high, const std::function<void()> &paint)
{
    GLuint t = 0, f = 0;
    glGenTextures(1, &t);
    glBindTexture(GL_TEXTURE_2D, t);
    glTexStorage2D(GL_TEXTURE_2D, 1, GL_RGBA8, wide, high);
    glGenFramebuffers(1, &f);
    glBindFramebuffer(GL_FRAMEBUFFER, f);
    glFramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_TEXTURE_2D, t, 0);
    glViewport(0, 0, wide, high);
    paint();
    Picture p{wide, high, std::vector<uint8_t>(size_t(wide) * high * 4)};
    glReadPixels(0, 0, wide, high, GL_RGBA, GL_UNSIGNED_BYTE, p.px.data());
    glDeleteFramebuffers(1, &f);
    glDeleteTextures(1, &t);
    return p;
}

[[maybe_unused]] Picture picture(World &w, int wide, int high) { return picture(wide, high, [&] { w.paint(); }); }

int things() // on the card
{
    int n = 0;
    for (GLuint i = 1; i < 3000; ++i)
        n += glIsTexture(i) + glIsFramebuffer(i) + glIsVertexArray(i) + glIsProgram(i) + glIsShader(i);
    return n;
}

} // namespace
