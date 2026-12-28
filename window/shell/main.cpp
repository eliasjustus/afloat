// afloat-window SOCKET [FILE]: the window of the player that listens there; the file is where it remembers how it was. "afloat window" opens it.
#include "names.h"
#include "window.h"
#include <QDir>
#include <QFontDatabase>
#ifdef INVENTED
#include <QGuiApplication>
#else
#include "tray.h"
#include <QApplication>
#endif
#include <cstdio>
#include <cstring>

#ifdef INVENTED
#include "../scene/invented.h"
#endif
#ifdef _WIN32
#include <shobjidl.h>
#include <windows.h>
#endif

int main(int n, char **a)
{
    if (n == 2 && !std::strcmp(a[1], "--version")) { // it loads: all it needs is here
        std::puts("Afloat " AFLOAT_VERSION);
        return 0;
    }
#ifdef _WIN32 // one button in the taskbar with what the start menu opens (internal/programs)
    SetCurrentProcessExplicitAppUserModelID(L"Afloat.Afloat");
#endif
#ifdef INVENTED
    QGuiApplication app(n, a);
#else
    QApplication app(n, a);
    app.setQuitOnLastWindowClosed(false); // the player answers a close, including while the tray menu is open
#endif
    app.setApplicationName("Afloat");
    app.setDesktopFileName("afloat");
#ifdef INVENTED // for looking: a library that isn't there, its pictures from a folder
    const bool first = app.arguments().value(2) == "first"; // as on somebody's first day
    Invented invented(first ? 0 : 260, app.arguments().value(1));
    if (first || app.arguments().value(2) == "bare")
        invented.bare();
    invented.only = true;
    const QString socket = invented.socket();
#else
    const QString socket = app.arguments().value(1);
#endif
    if (socket.isEmpty()) {
        std::fputs("The window is opened by: afloat window\n", stderr);
        return 2;
    }
    giveNames();
    const QDir fonts(app.applicationDirPath() + "/fonts"); // a download brings its lettering along
    for (const QString &f : fonts.entryList(QDir::Files))
        QFontDatabase::addApplicationFont(fonts.filePath(f));
    Player player;
    Window window(player);
    QObject::connect(&window, &Window::failed, &app, [](const QString &why) {
        std::fputs((why + "\n").toUtf8().constData(), stderr);
        QCoreApplication::exit(1);
    }, Qt::QueuedConnection);
    QTimer again; // a player that ended may come back
    again.setInterval(2000);
    QObject::connect(&again, &QTimer::timeout, &app, [&] { player.open(socket); });
    QObject::connect(&player, &Player::closed, &again, qOverload<>(&QTimer::start));
    QObject::connect(&player, &Player::opened, &again, &QTimer::stop);
    QObject::connect(&player, &Player::ended, &app, [] { QCoreApplication::exit(); });
    QObject::connect(&app, &QCoreApplication::aboutToQuit, &window, [&] { window.scene.ends(); });
    player.open(socket);
#ifdef INVENTED
    window.remember({}); // first and bare are preview modes, never file names
#else
    window.remember(app.arguments().value(2));
    Tray tray(window, player);
#endif
    window.show();
    return app.exec();
}
