#pragma once
#include <QMenu>
#include <QSystemTrayIcon>

class Player;
class Window;

class Tray {
public:
    Tray(Window &, Player &);

private:
    QMenu menu_;
    QSystemTrayIcon icon_;
};
