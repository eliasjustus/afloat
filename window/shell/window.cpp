#include "window.h"
#include "names.h"
#include <QAccessible>
#include <QClipboard>
#include <QCoreApplication>
#include <QDir>
#include <QDropEvent>
#include <QFile>
#include <QFileInfo>
#include <QGuiApplication>
#include <QInputMethod>
#include <QInputMethodEvent>
#include <QKeyEvent>
#include <QMouseEvent>
#include <QProcess>
#include <QUrl>
#include <QScreen>
#include <QTouchEvent>
#include <QWheelEvent>
#include <cmath>
#include <cstdio>
#include <tuple>
#include <utility>

Window::Window(Player &player) : scene(player), player_(player)
{
    gl_.prepare(this);
    setTitle("Afloat");
    setMinimumSize({480, 300});
    clock_.start();
    next_.setSingleShot(true);
    next_.setTimerType(Qt::PreciseTimer);
    connect(&next_, &QTimer::timeout, this, &QWindow::requestUpdate); // which comes once the window is seen
    connect(&scene, &Scene::woke, this, &Window::stir);
    connect(&scene, &Scene::spoken, this, [this](const QString &what) { speaks(*this, what); });
#ifndef INVENTED
    // A downloaded Afloat lies in a folder for its version, and the starter beside that.
#ifdef _WIN32
    const QString starter = "/Afloat.exe";
#else
    const QString starter = "/afloat";
#endif
    scene.starter = [starter](const QString &does) { return QProcess::startDetached(QFileInfo(QCoreApplication::applicationDirPath()).path() + starter, {does}); };
    up_ = qEnvironmentVariable("AFLOAT_UP"); // the starter waits for that file, see cmd/starter
#endif
    connect(&player, &Player::opened, this, [this] { answered_ = true; });
    connect(&player, &Player::wantedInFront, this, &Window::come);
    connect(&player, &Player::putAway, this, [this] {
        answer_.stop();
        leaving_ = false;
        away_ = true;
        scene.ends();
        // The player can answer before the first frame, or both answers
        // can arrive between frames. The starter needs proof of both.
        if (pictures_ || up_.isEmpty())
            putAway();
    });
    connect(&player, &Player::stays, this, [this] {
        answer_.stop();
        leaving_ = false;
        if (away_)
            showPlayer();
    });
    connect(&player, &Player::closed, this, [this] {
        if (leaving_ || away_)
            QCoreApplication::exit();
    });
    answer_.setSingleShot(true);
    connect(&answer_, &QTimer::timeout, this, [] { QCoreApplication::exit(); });
}

Window::~Window()
{
    if (keep_.isActive())
        save();
    if (begun_ && gl_.makeCurrent(this)) {
        scene.close();
        gl_.doneCurrent();
    }
}

void Window::remember(const QString &path)
{
    const Kept k = path.isEmpty() ? Kept{} : Kept::read(path);
    QSize size(k.w, k.h);
    if (const QScreen *s = screen(); s && !QFile::exists(path)) // the first time it leaves room for its frame and a panel
        size = size.boundedTo({s->availableSize().width() * 24 / 25, s->availableSize().height() * 7 / 8}).expandedTo(minimumSize());
    resize(size);
    scene.bends = k.bends;
    scene.calm = k.calm;
    scene.hand = Scene::Hand(k.hand);
    scene.still = k.still;
    scene.light = k.light;
    if (path.isEmpty())
        return;
    kept_ = path;
    scene.remember(QFileInfo(path).absolutePath());
    keep_.setSingleShot(true);
    keep_.setInterval(700); // a hand that is still pulling at the edge
    saved_ = k;
    connect(&keep_, &QTimer::timeout, this, &Window::save);
    connect(&scene, &Scene::chosen, &keep_, qOverload<>(&QTimer::start));
}

void Window::save()
{
    Kept k{saved_.w, saved_.h, scene.bends, scene.calm, int(scene.hand), scene.still, scene.light};
    if (!(windowStates() & (Qt::WindowFullScreen | Qt::WindowMaximized))) {
        k.w = width();
        k.h = height();
    }
    if (!(k == saved_) && k.write(kept_))
        saved_ = k;
}

void Window::measure()
{
    w_ = std::max(1, int(std::lround(width() * devicePixelRatio())));
    h_ = std::max(1, int(std::lround(height() * devicePixelRatio())));
    scene.scale = float(devicePixelRatio());
}

bool Window::begin()
{
    if (!gl_.create() || !gl_.makeCurrent(this)) {
        emit failed("Afloat's window needs a graphics driver with OpenGL ES 3.");
        return false;
    }
#ifdef Q_OS_WIN // Direct3D takes seconds to make the drawings the first time, and Windows shows white till something is drawn
    glClearColor(.05f, .05f, .06f, 1);
    glClear(GL_COLOR_BUFFER_BIT);
    gl_.swapBuffers(this);
    if (!kept_.isEmpty())
        world::Program::keepIn(QFileInfo(kept_).dir().filePath("drawings").toStdWString());
#endif
    measure();
    strain_.drawnBy(reinterpret_cast<const char *>(glGetString(GL_RENDERER)));
    ease();
    if (const std::string wrong = scene.open(w_, h_, [this](double busy) { if (strain_.begins(busy)) ease(); }); !wrong.empty()) {
        emit failed("Afloat's window can't be drawn here: " + QString::fromStdString(wrong));
        return false;
    }
    last_ = due_ = now();
    return begun_ = true;
}

// As much of the river as this computer keeps up with.
void Window::ease()
{
    const Strain::Level &l = strain_.level();
    scene.detail({l.sheets, l.paint, l.each});
}

void Window::stir()
{
    if (!away_ && begun_ && !next_.isActive())
        next_.start(0);
}

void Window::turn()
{
    if (!isExposed())
        return;
    if (!begun_ && !begin())
        return;
    const double t = now(), most = strain_.level().most, rate = std::min(most, scene.pictures(screen() ? std::clamp(screen()->refreshRate(), 30., 240.) : 60));
    if (rate <= 0 && !seen_) { // it rests till something stirs it
        last_ = due_ = t;
        return;
    }
    if (seen_ || t >= due_ - .0015) {
        seen_ = false;
        due_ = std::max(due_ + 1 / std::max(rate, scene.still ? 4. : std::min(most, 30.)), t);
        if (!gl_.makeCurrent(this)) {
            emit failed("The graphics card is gone.");
            return;
        }
        const double passed = t - last_, dt = std::clamp(passed, .001, scene.still ? .3 : .1);
        last_ = t;
        const bool timed = !scene.still && passed < 1 && strain_.looks(t, rate);
        const auto done = [&] { // all that was asked of the card so far
            if (timed)
                glFinish();
            return now();
        };
        const double before = done();
        scene.advance(dt);
        const double water = done();
        glBindFramebuffer(GL_FRAMEBUFFER, gl_.defaultFramebufferObject());
        glViewport(0, 0, w_, h_);
        scene.paint();
        if (const double painted = done(); timed && strain_.took(t, water - before, painted - water, passed))
            ease();
        else if (!timed)
            strain_.rest();
        gl_.swapBuffers(this);
        if (++pictures_ == 90)
            world::Program::keep();
        drew();
        if (away_)
            return putAway();
        started();
        letGo(); // whatever led to another page
        tell();
    }
    next_.start(std::max(0, int((due_ - now()) * 1000)));
}

void Window::started()
{
    if (up_.isEmpty() || !answered_ || !pictures_)
        return;
    QFile sign(std::exchange(up_, {}));
    if (!sign.open(QIODevice::WriteOnly))
        std::fputs("Whoever started the window can't be told that it is there.\n", stderr);
}

void Window::putAway()
{
    started();
    if (begun_)
        gl_.doneCurrent();
    hide();
}

void Window::point(QPointF at) { scene.point(float(at.x() * devicePixelRatio()), float(at.y() * devicePixelRatio())); }

// One finger is followed. Without this it would be taken for a pointer whose button is down from the start.
void Window::touch(const QTouchEvent &e)
{
    using Finger = Scene::Finger;
    if (!gl_.makeCurrent(this))
        return;
    const float d = float(devicePixelRatio());
    const auto tell = [&](Finger what, QPointF at) { scene.finger(what, float(at.x()) * d, float(at.y()) * d, double(e.timestamp()) * 1e-3); };
    if (e.type() == QEvent::TouchCancel) {
        tell(Finger::Lost, {});
        finger_ = -1;
    } else
        for (const QEventPoint &p : e.points()) {
            if (p.state() == QEventPoint::Pressed && finger_ < 0) {
                finger_ = p.id();
                tell(Finger::Comes, p.position());
            } else if (p.id() == finger_ && p.state() == QEventPoint::Updated)
                tell(Finger::Moves, p.position());
            else if (p.id() == finger_ && p.state() == QEventPoint::Released) {
                finger_ = -1;
                tell(Finger::Goes, p.position());
            }
        }
    letGo();
}

void Window::act(const Scene::Spot &s)
{
    if (begun_ && gl_.makeCurrent(this))
        scene.act(s);
    letGo();
}

QRect Window::lies(const world::Box &b) const
{
    const double d = devicePixelRatio();
    return QRectF(b.x / d, b.y / d, b.w / d, b.h / d).toRect().translated(mapToGlobal(QPoint(0, 0)));
}

bool Window::event(QEvent *e)
{
    switch (e->type()) {
#ifndef INVENTED
    case QEvent::Close:
        e->ignore(); // the player decides whether to end, dismiss this window or keep it in the tray
        leave(false);
        return true;
#endif
    case QEvent::UpdateRequest:
        turn();
        return true;
    case QEvent::Expose:
        // It is seen again. One picture comes at once: on Wayland an update that was asked for before may never arrive
        // (a first picture that takes longer than a tenth of a second is enough), and till one is drawn no other does.
        if (isExposed()) {
            seen_ = true;
            turn();
        }
        return true;
    case QEvent::Resize:
#if QT_VERSION >= QT_VERSION_CHECK(6, 6, 0) // before it, a change of scale comes as a new size only
    case QEvent::DevicePixelRatioChange:
#endif
        if (!kept_.isEmpty())
            keep_.start();
        if (const auto was = std::tuple(w_, h_, scene.scale); begun_) {
            measure();
            if (was != std::tuple(w_, h_, scene.scale) && gl_.makeCurrent(this))
                scene.resize(w_, h_);
            stir();
        }
        break;
    case QEvent::DragEnter:
    case QEvent::DragMove: // is sent as the one before it
        if (auto *d = static_cast<QDragMoveEvent *>(e); !words(d->mimeData()).isEmpty() || !lists(d->mimeData()).isEmpty()) {
            d->setDropAction(Qt::CopyAction); // it is only read, whatever a file manager offers first
            d->accept();
        } else
            e->ignore();
        return true;
    case QEvent::Drop: {
        auto *d = static_cast<QDropEvent *>(e);
        if (const QString file = words(d->mimeData()); !file.isEmpty()) {
            player_.takeWords(file);
            d->setDropAction(Qt::CopyAction);
            d->accept();
        } else if (const QStringList files = lists(d->mimeData()); !files.isEmpty()) {
            player_.openLists(files);
            d->setDropAction(Qt::CopyAction);
            d->accept();
        }
        return true;
    }
    default:
        break;
    }
    // Closing and quitting also work before the graphics card is ready.
    if (!begun_ && e->type() != QEvent::KeyPress)
        return QWindow::event(e);
    // What is done may reach the card.
    switch (e->type()) {
    case QEvent::KeyPress: {
        auto *k = static_cast<QKeyEvent *>(e);
        const auto held = k->modifiers() & (Qt::ControlModifier | Qt::AltModifier | Qt::MetaModifier);
        const bool ctrl = held == Qt::ControlModifier;
        const bool quit = ctrl && k->key() == Qt::Key_Q;
        const bool copy = ctrl && k->key() == Qt::Key_C;
        if (quit || k->matches(QKeySequence::Close) || (ctrl && k->key() == Qt::Key_W) || (copy && !scene.types() && !scene.noteTakes())) {
            leave(quit);
            return true;
        }
        if (!begun_)
            return QWindow::event(e);
        gl_.makeCurrent(this);
        if (k->matches(QKeySequence::Paste))
            scene.write(QGuiApplication::clipboard()->text());
        else if (k->key() == Qt::Key_F11)
            setWindowStates(windowStates() ^ Qt::WindowFullScreen);
        else if (scene.shortcut(k->key(), k->modifiers()))
            k->accept();
        else if (held == Qt::NoModifier || held == (Qt::ControlModifier | Qt::AltModifier)) // the last one is AltGr on some systems
            k->setAccepted(scene.key(k->key(), k->text(), k->isAutoRepeat()));
        else
            k->ignore();
        letGo();
        return true;
    }
    case QEvent::InputMethod: {
        const auto *m = static_cast<QInputMethodEvent *>(e);
        gl_.makeCurrent(this);
        scene.input(m->commitString(), m->preeditString());
        QGuiApplication::inputMethod()->update(Qt::ImCursorRectangle);
        e->accept();
        return true;
    }
    case QEvent::InputMethodQuery: {
        auto *q = static_cast<QInputMethodQueryEvent *>(e);
        const double d = devicePixelRatio();
        const world::Box c = scene.caret();
        q->setValue(Qt::ImEnabled, true);
        q->setValue(Qt::ImHints, int(Qt::ImhNoPredictiveText | Qt::ImhNoAutoUppercase | (scene.hides() ? Qt::ImhHiddenText | Qt::ImhSensitiveData : Qt::ImhNone)));
        q->setValue(Qt::ImCursorRectangle, QRectF(c.x / d, c.y / d, c.w, c.h / d));
        e->accept();
        return true;
    }
    case QEvent::Enter:
        scene.button(QGuiApplication::mouseButtons() & Qt::LeftButton);
        return true;
    case QEvent::MouseMove:
        scene.button(static_cast<QMouseEvent *>(e)->buttons() & Qt::LeftButton);
        point(static_cast<QMouseEvent *>(e)->position());
        return true;
    case QEvent::MouseButtonPress:
        if (const auto *m = static_cast<QMouseEvent *>(e); m->button() == Qt::RightButton) {
            scene.button(false); // where the window goes on moving, its end isn't told here
            startSystemMove();
        } else if (m->button() == Qt::LeftButton) {
            gl_.makeCurrent(this);
            point(m->position());
            scene.press();
            letGo();
        }
        return true;
    case QEvent::MouseButtonRelease:
        if (static_cast<QMouseEvent *>(e)->button() == Qt::LeftButton)
            scene.release();
        return true;
    case QEvent::TouchBegin:
    case QEvent::TouchUpdate:
    case QEvent::TouchEnd:
    case QEvent::TouchCancel:
        touch(*static_cast<QTouchEvent *>(e));
        e->accept();
        return true;
    case QEvent::Leave:
        scene.leave();
        return true;
    case QEvent::Wheel: {
        const auto *w = static_cast<QWheelEvent *>(e);
        scene.wheel(-(w->pixelDelta().isNull() ? w->angleDelta().y() / 120. : w->pixelDelta().y() / 15.));
        return true;
    }
    default:
        return QWindow::event(e);
    }
}

void Window::leave(bool quit)
{
#ifdef INVENTED
    Q_UNUSED(quit);
    close();
#else
    if (leaving_ && !quit)
        return;
    ++move_;
    way_ = Way::none;
    asked_ = false;
    leaving_ = true;
    answer_.start(5000);
    if (player_.isOpen())
        player_.leave(quit);
    else if (player_.connecting())
        connect(&player_, &Player::opened, this, [this, quit] { player_.leave(quit); }, Qt::SingleShotConnection);
    else
        QCoreApplication::exit(); // never start a player to quit it
#endif
}

// The player hears that the window is there only once that is so: where it doesn't come, another one opens.
void Window::come(const QString &token)
{
    if (!token.isEmpty())
        qputenv("XDG_ACTIVATION_TOKEN", token.toUtf8());
    asked_ = true;
    showPlayer();
}

void Window::showPlayer()
{
    if (leaving_)
        return;
    if (std::exchange(away_, false)) {
        player_.shown();
        setWindowStates(windowStates() & ~Qt::WindowMinimized);
        show();
        raise();
        requestActivate();
        return isHere();
    }
#ifdef _WIN32 // which brings a window that is told to, also from another desktop
    if (windowStates() & Qt::WindowMinimized)
        setWindowStates(windowStates() & ~Qt::WindowMinimized);
    raise();
    requestActivate();
    seen_ = true; // it may have rested, and then nothing says that it is seen again
    stir();
    return isHere();
#endif
    if (way_ != Way::none)
        return;
    if (isActive() && isExposed())
        return isHere();
    if (!isExposed() || windowStates() & Qt::WindowMinimized || !QGuiApplication::platformName().startsWith("wayland")) // X11 doesn't say whether it is seen
        return comeAnew();
    seen_ = true; // a picture that nobody sees isn't asked for again, and then it isn't exposed any more
    stir();
    QTimer::singleShot(250, this, [this, move = move_] {
        if (move != move_ || way_ != Way::none)
            return;
        if (!isExposed())
            return comeAnew();
        isHere();
        raise();
        requestActivate();
        QTimer::singleShot(400, this, [this, move] { // some desktops only mark it then
            if (move == move_ && !isActive() && way_ == Way::none)
                comeAnew();
        });
    });
}

void Window::isHere()
{
    if (std::exchange(asked_, false))
        player_.cameToFront();
}

// A window that opens does so where the listener is, and that is all that every desktop does alike.
void Window::comeAnew()
{
    way_ = Way::goes;
    as_ = windowStates() & ~Qt::WindowMinimized;
    const bool plain = windowStates() == Qt::WindowNoState;
    if (!plain) // so that the desktop still knows its size without that
        setWindowStates(Qt::WindowNoState);
    QTimer::singleShot(plain ? 0 : 150, this, [this, move = move_] {
        if (move != move_)
            return;
        if (QGuiApplication::platformName() == "xcb")
            setFramePosition(framePosition()); // else it finds another place
        gl_.doneCurrent(); // what it draws on goes, too
        setVisible(false);
        QTimer::singleShot(60, this, [this, move] { // X11's window managers have to see it go first, or it may stay away
            if (move != move_)
                return;
            way_ = Way::comes;
            setVisible(true);
            raise();
            requestActivate();
        });
    });
}

// A picture was drawn. The second one is asked for only where the first was seen.
void Window::drew()
{
    if (way_ == Way::comes) {
        way_ = Way::came;
        seen_ = true;
        if (as_ != Qt::WindowNoState)
            setWindowStates(as_);
    } else if (way_ == Way::came) {
        way_ = Way::none;
        isHere();
    }
}

// What an input method composes for a page belongs to no other.
void Window::letGo()
{
    if (hid_ != scene.hides()) { // nothing of a password is to be learned
        hid_ = scene.hides();
        QGuiApplication::inputMethod()->update(Qt::ImHints);
    }
    if (!scene.cut())
        return;
    QGuiApplication::inputMethod()->reset(); // what it says to that is dropped
    scene.letGo();
}

QString Window::words(const QMimeData *all)
{
    for (const QUrl &u : all ? all->urls() : QList<QUrl>())
        if (u.isLocalFile() && u.toLocalFile().endsWith(".lrc", Qt::CaseInsensitive))
            return u.toLocalFile();
    return {};
}

QStringList Window::lists(const QMimeData *all)
{
    QStringList found;
    for (const QUrl &u : all ? all->urls() : QList<QUrl>())
        for (const char *kind : {".csv", ".tsv", ".json", ".zip"})
            if (u.isLocalFile() && u.toLocalFile().endsWith(kind, Qt::CaseInsensitive))
                found << u.toLocalFile();
    return found;
}

QAccessibleInterface *Window::accessibleRoot() const { return QAccessible::queryAccessibleInterface(const_cast<Window *>(this)); }

void Window::tell()
{
    if (!QAccessible::isActive())
        return;
    const Scene::Spot *s = scene.inHand();
    const int64_t id = s ? s->id : 0;
    if (id == told_)
        return;
    told_ = id;
    if (s)
        focused(*this, id);
}
