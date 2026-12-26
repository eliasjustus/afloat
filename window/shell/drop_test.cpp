// A file of words or of playlists that is dropped on the window is read there and stays where it was.
#include "window.h"
#include <QDropEvent>
#include <QGuiApplication>
#include <cstdio>

int main(int n, char **with)
{
    qputenv("QT_QPA_PLATFORM", "offscreen");
    const QGuiApplication app(n, with);
    Player player;
    Window window(player);
    int wrong = 0;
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
