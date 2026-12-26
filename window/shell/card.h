#pragma once
#include <QWindow>

// What the window draws with. On Linux that is Qt's own way to OpenGL ES. Windows' drivers often have none, so there it is
// ANGLE, which does it with Direct3D; Qt knows nothing of it.
#ifdef Q_OS_WIN
class Card {
public:
    ~Card();
    void prepare(QWindow *);
    bool create() { return true; } // with the window it draws in, at makeCurrent
    bool makeCurrent(QWindow *);
    void doneCurrent();
    void swapBuffers(QWindow *);
    unsigned defaultFramebufferObject() const { return 0; }

private:
    bool begin(QWindow *);
    void *display_ = nullptr, *config_ = nullptr, *context_ = nullptr, *surface_ = nullptr;
    WId of_ = 0;
};
#else
#include <QOpenGLContext>
class Card : public QOpenGLContext {
public:
    void prepare(QWindow *);
};
#endif
