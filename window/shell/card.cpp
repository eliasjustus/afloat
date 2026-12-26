#include "card.h"

#ifndef Q_OS_WIN
#include <QSurfaceFormat>

void Card::prepare(QWindow *w)
{
    QSurfaceFormat f;
    f.setRenderableType(QSurfaceFormat::OpenGLES);
    f.setVersion(3, 0);
    f.setSwapInterval(0); // it keeps its own time
    f.setAlphaBufferSize(0);
    f.setDepthBufferSize(0);
    f.setStencilBufferSize(0);
    w->setFormat(f);
    setFormat(f);
    w->setSurfaceType(QSurface::OpenGLSurface);
}

#else
#include <EGL/egl.h>

void Card::prepare(QWindow *w) { w->setSurfaceType(QSurface::RasterSurface); } // Qt draws nothing in it

bool Card::begin(QWindow *w)
{
    if (!display_) {
        const EGLDisplay d = eglGetDisplay(EGL_DEFAULT_DISPLAY);
        if (d == EGL_NO_DISPLAY || !eglInitialize(d, nullptr, nullptr))
            return false;
        const EGLint want[] = {EGL_SURFACE_TYPE, EGL_WINDOW_BIT, EGL_RENDERABLE_TYPE, EGL_OPENGL_ES3_BIT, EGL_RED_SIZE, 8, EGL_GREEN_SIZE, 8, EGL_BLUE_SIZE, 8, EGL_NONE};
        EGLint some = 0;
        if (!eglChooseConfig(d, want, &config_, 1, &some) || !some)
            return false;
        display_ = d;
    }
    if (!context_) {
        const EGLint three[] = {EGL_CONTEXT_MAJOR_VERSION, 3, EGL_NONE};
        if (context_ = eglCreateContext(display_, config_, EGL_NO_CONTEXT, three); !context_)
            return false;
    }
    if (!surface_ || of_ != w->winId()) {
        if (surface_)
            eglDestroySurface(display_, surface_);
        of_ = w->winId();
        surface_ = eglCreateWindowSurface(display_, config_, reinterpret_cast<HWND>(of_), nullptr);
    }
    return surface_;
}

bool Card::makeCurrent(QWindow *w)
{
    if (!begin(w) || !eglMakeCurrent(display_, surface_, surface_, context_))
        return false;
    eglSwapInterval(display_, 0); // it keeps its own time
    return true;
}

void Card::doneCurrent()
{
    if (display_)
        eglMakeCurrent(display_, EGL_NO_SURFACE, EGL_NO_SURFACE, EGL_NO_CONTEXT);
}

void Card::swapBuffers(QWindow *) { eglSwapBuffers(display_, surface_); }

Card::~Card()
{
    if (!display_)
        return;
    doneCurrent();
    if (surface_)
        eglDestroySurface(display_, surface_);
    if (context_)
        eglDestroyContext(display_, context_);
    eglTerminate(display_);
}
#endif
