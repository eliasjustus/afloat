#include "tray.h"
#include "window.h"
#include <QAction>

Tray::Tray(Window &window, Player &player) : icon_(QIcon(":/afloat.ico"))
{
    window.setIcon(icon_.icon());
    QAction *song = menu_.addAction("Afloat");
    song->setEnabled(false);
    menu_.addAction("Show Afloat", &window, &Window::showPlayer);
    menu_.addSeparator();
    QAction *previous = menu_.addAction("Previous", &player, &Player::previous);
    QAction *play = menu_.addAction("Play", &player, &Player::toggle);
    QAction *next = menu_.addAction("Next", &player, &Player::next);
    menu_.addSeparator();
    QAction *keep = menu_.addAction("Keep playing after close", &player, &Player::setBackground);
    keep->setCheckable(true);
    menu_.addAction("Quit Afloat", &window, [&window] { window.leave(true); });

    const auto refresh = [=, &player] {
        const auto &now = player.now();
        const bool ready = player.ready(), has = ready && player.at() >= 0;
        const auto &s = player.song(player.playing());
        QString title = has ? s.title : ready ? "Nothing playing" : "Connecting…";
        if (has && !s.artist.isEmpty())
            title += " — " + s.artist;
        title = title.simplified();
        if (title.size() > 56)
            title = title.left(title.at(54).isHighSurrogate() ? 54 : 55) + "…";
        song->setText(title.replace("&", "&&"));
        previous->setEnabled(has);
        next->setEnabled(has);
        play->setEnabled(ready && !player.queue().empty());
        play->setText(now.playing || now.waiting ? "Pause" : "Play");
        keep->setEnabled(ready);
        keep->setChecked(now.background);
    };
    QObject::connect(&player, &Player::nowChanged, &icon_, refresh);
    QObject::connect(&player, &Player::queueChanged, &icon_, refresh);
    QObject::connect(&player, &Player::songsChanged, &icon_, refresh);
    QObject::connect(&icon_, &QSystemTrayIcon::activated, &window, [&window](QSystemTrayIcon::ActivationReason why) {
        if (why == QSystemTrayIcon::Trigger || why == QSystemTrayIcon::DoubleClick)
            window.showPlayer();
    });
    refresh();
    icon_.setToolTip("Afloat");
    icon_.setContextMenu(&menu_);
    icon_.show();
}
