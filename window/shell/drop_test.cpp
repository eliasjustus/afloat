// A file of words or of playlists that is dropped on the window is read there and stays where it was.
#include "window.h"
#include "kept.h"
#include <QTemporaryDir>
#include <QDropEvent>
#include <QGuiApplication>
#include <QKeyEvent>
#include <QLocalServer>
#include <cstdio>

int main(int n, char **with)
{
    qputenv("QT_QPA_PLATFORM", "offscreen");
    const QGuiApplication app(n, with);
    Player player;
    Window window(player);
    int wrong = 0;
    QTemporaryDir dir;
    if (!dir.isValid())
        return 1;
    // A close shortcut before the first frame still reaches the player.
    QLocalServer server;
    if (!server.listen(dir.filePath("socket")))
        return 1;
    for (Qt::Key key : {Qt::Key_W, Qt::Key_C, Qt::Key_Q}) {
        Player first;
        Window early(first);
        first.open(server.fullServerName());
        if (!server.waitForNewConnection(2000))
            return 1;
        QLocalSocket *end = server.nextPendingConnection();
        QKeyEvent press(QEvent::KeyPress, key, Qt::ControlModifier);
        QCoreApplication::sendEvent(&early, &press);
        QCoreApplication::processEvents();
        if (!end->bytesAvailable())
            end->waitForReadyRead(1000);
        const QByteArray asks = end->readAll();
        if (!asks.contains(key == Qt::Key_Q ? R"("do":"quit")" : R"("do":"close")"))
            wrong = 1, std::printf("FAIL early Ctrl+%c: %s\n", int(key), asks.constData());
        delete end;
    }
    { // Closed while something would be lost, it stays, and can be closed again.
        Player first;
        Window kept(first);
        first.open(server.fullServerName());
        if (!server.waitForNewConnection(2000))
            return 1;
        QLocalSocket *end = server.nextPendingConnection();
        for (int time = 1; time < 3; ++time) {
            QKeyEvent press(QEvent::KeyPress, Qt::Key_W, Qt::ControlModifier);
            QCoreApplication::sendEvent(&kept, &press);
            QCoreApplication::processEvents();
            if (!end->bytesAvailable())
                end->waitForReadyRead(1000);
            if (!end->readAll().contains(R"("do":"close")"))
                wrong = 1, std::printf("FAIL close %d isn't said\n", time);
            end->write("{\"said\":\"why\",\"stays\":true}\n");
            end->flush();
            for (int i = 0; i < 20; ++i)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 10);
        }
        delete end;
    }
    const QString file = dir.filePath("window");
    {
        Window quick(player);
        quick.remember(file);
        quick.scene.still = true;
        emit quick.scene.chosen();
    }
    if (!Kept::read(file).still)
        wrong = 1, std::puts("FAIL last choice lost on closing");
    for (const char *name : {"words.lrc", "Night drive (1).CSV", "my_spotify_data.zip", "words.txt"})
        for (const auto holds : {Qt::KeyboardModifiers(), Qt::KeyboardModifiers(Qt::ShiftModifier)}) { // which asks to move it
            const bool song = QByteArray(name) != "words.txt";
            QMimeData file;
            file.setUrls({QUrl::fromLocalFile(QString("/nowhere/") + name)});
            const Qt::DropActions may = Qt::CopyAction | Qt::MoveAction;
            QDragEnterEvent comes({40, 40}, may, &file, Qt::LeftButton, holds);
            QDragMoveEvent moves({50, 50}, may, &file, Qt::LeftButton, holds);
            QDropEvent drops({50, 50}, may, &file, Qt::LeftButton, holds);
            for (QDropEvent *e : std::initializer_list<QDropEvent *>{&comes, &moves, &drops}) {
                e->ignore();
                QCoreApplication::sendEvent(&window, e);
                if (e->isAccepted() != song || (song && e->dropAction() != Qt::CopyAction))
                    wrong = 1, std::printf("FAIL %s, event %d: taken %d, as %d\n", name, int(e->type()), e->isAccepted(), int(e->dropAction()));
            }
        }
    std::puts(wrong ? "failed" : "passed");
    return wrong;
}
