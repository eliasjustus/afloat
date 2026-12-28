#pragma once
#include "../scene/scene.h"
#include "card.h"
#include "kept.h"
#include "strain.h"
#include <QElapsedTimer>
#include <QMimeData>
#include <QTimer>
#include <QWindow>

// The window: it gives the scene a graphics card, time, a hand and keys, and says to a screen reader what lies in it.
class Window : public QWindow {
    Q_OBJECT
public:
    explicit Window(Player &);
    ~Window() override;

    Scene scene;
    void remember(const QString &path); // before it is shown: how it was the last time, and from now on
    void act(const Scene::Spot &); // for a screen reader
    void come(const QString &token = {}); // to where the listener is, and into their hand
    void showPlayer(); // from the tray
    void leave(bool quit);
    QRect lies(const world::Box &) const; // on the desktop

signals:
    void failed(const QString &why); // it can't be drawn here

protected:
    bool event(QEvent *) override;
    QAccessibleInterface *accessibleRoot() const override;

private:
    Player &player_;
    Card gl_;
    QTimer next_, keep_;
    Kept saved_;
    void save();
    QString kept_; // where that is
    QElapsedTimer clock_;
    double last_ = 0, due_ = 0; // seconds
    Strain strain_;
    int w_ = 0, h_ = 0;
    int pictures_ = 0; // drawn so far
    bool begun_ = false, seen_ = false; // it is seen again, and hasn't been drawn since
    bool hid_ = false;
    QString up_; // the file that says that the window is there, until it does
    bool answered_ = false; // the player has told everything once
    void letGo();
    enum class Way { none, goes, comes, came } way_ = Way::none; // to another workspace
    Qt::WindowStates as_;                                        // how it is there
    bool away_ = false, leaving_ = false;
    QTimer answer_; // timeout on a player that has stopped answering
    unsigned move_ = 0; // a close cancels delayed moves
    bool asked_ = false;                                         // to come, and it hasn't said yet that it did
    void comeAnew();
    void drew();
    void started();
    void putAway();
    void isHere();
    int64_t told_ = 0; // the row a screen reader was told of last

    double now() const { return clock_.nsecsElapsed() * 1e-9; }
    bool begin();
    void ease();
    void measure();
    void turn(); // one picture, if it is time
    void stir();
    void point(QPointF);
    void touch(const QTouchEvent &);
    int finger_ = -1; // the one that is followed
    void tell();
    static QString words(const QMimeData *); // a file of them
    static QStringList lists(const QMimeData *); // files that may hold playlists
};
