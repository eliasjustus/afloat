// For looking at the bottle without a window, with a player that is invented and sends nothing: bottle_look FOLDER WIDTH HEIGHT COVERS|first STEP...
// Steps: run=SECONDS shot=NAME due=first|passing|back wish=TEXT failed=NAME refuses=WHY type=TEXT enter send esc press=N (a spot of the bottle's) point=X,Y click song=N light still time=SECONDS
#include "../world/testing.h"
#include "invented.h"
#include "scene.h"
#include <QElapsedTimer>
#include <QGuiApplication>
#include <QImage>
#include <QThread>
#include <cstring>
#include <random>

int main(int n, char **a)
{
    qputenv("QT_QPA_PLATFORM", "offscreen");
    QGuiApplication app(n, a);
    if (n < 6 || !card())
        return 1;
    const int w = atoi(a[2]), h = atoi(a[3]);
    const bool first = !strcmp(a[4], "first"); // as at the first start: nothing is there, and no source
    Invented invented(first ? 0 : 260, first ? "" : a[4]);
    if (first)
        invented.bare();
    Player player;
    Scene scene(player);
    if (const std::string wrong = scene.open(w, h); !wrong.empty()) {
        std::puts(wrong.c_str());
        return 1;
    }
    player.open(invented.socket());
    double rate = 60;
    const auto run = [&](double s) {
        for (int i = 0; i < std::lround(s * rate); ++i) {
            for (int k = 0; k < 3; ++k)
                QCoreApplication::processEvents();
            scene.advance(1 / rate);
        }
        QThread::msleep(2);
    };
    const auto settle = [&] { for (int i = 0; i < 40; ++i) QThread::msleep(10), run(.05); };
    settle();
    for (int i = 5; i < n; ++i) {
        const QString s = a[i], what = s.section('=', 0, 0), v = s.section('=', 1);
        if (what == "run")
            run(v.toDouble());
        else if (what == "rate")
            rate = v.toDouble();
        else if (what == "shot") {
            const Picture p = picture(w, h, [&] { scene.paint(); });
            QImage(p.px.data(), w, h, w * 4, QImage::Format_RGBX8888).flipped(Qt::Vertical).save(QString(a[1]) + "/" + v + ".png");
        } else if (what == "due")
            invented.tellFeedback({{"due", v}}), run(.1);
        else if (what == "wish")
            invented.tellFeedback({{"answers", v}});
        else if (what == "failed") {
            invented.tellFeedback({{"failed", invented.feedback["failed"].toInt() + 1}, {"name", v}});
            invented.tellNow("Skipped: Late Garden");
        } else if (what == "refuses")
            invented.unsent = v;
        else if (what == "send")
            scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
        else if (what == "type")
            for (const QChar c : v)
                scene.key(0, QString(c));
        else if (what == "enter")
            scene.key(Qt::Key_Return, "\r");
        else if (what == "esc")
            scene.key(Qt::Key_Escape, {});
        else if (what == "key")
            scene.key(v.toInt(), {});
        else if (what == "press") {
            bool found = false;
            for (const Scene::Spot &q : scene.spots())
                if (q.act == Scene::Act::Bottle && q.n == v.toInt()) {
                    scene.point(q.box.x + q.box.w / 2, q.box.y + q.box.h / 2);
                    run(.1);
                    scene.press();
                    scene.release();
                    found = true;
                    break;
                }
            if (!found)
                std::printf("no spot %s\n", qPrintable(v));
        } else if (what == "wild") { // anything a hand and a keyboard do, in sizes that change
            std::mt19937 dice(v.toUInt());
            const auto one = [&](int most) { return int(dice() % unsigned(most)); };
            const QStringList says{"a", " ", "é", "😀", "\n", "word ", "夜", QString(700, 'w'), "line\r\nline"};
            const int keys[] = {Qt::Key_Escape, Qt::Key_Return, Qt::Key_Backspace, Qt::Key_Delete, Qt::Key_Left, Qt::Key_Right, Qt::Key_Up, Qt::Key_Down, Qt::Key_Home, Qt::Key_End, Qt::Key_Tab};
            int acts = 0, opened = 0;
            for (; acts < 1200; ++acts) {
                switch (one(9)) {
                case 0:
                    if (const int n = one(12); n < 3)
                        invented.tellFeedback({{"due", QStringList{"first", "passing", "back"}[n]}, {"answers", n == 2 ? "a wish" : ""}});
                    else if (n == 3)
                        invented.tellFeedback({{"failed", acts}, {"name", one(2) ? "“A” by B" : ""}});
                    else if (n == 4)
                        invented.unsent = one(2) ? "Not sent. Check your internet connection and try again." : "";
                    break;
                case 1: scene.key(keys[one(11)], {}); break;
                case 2: case 3: scene.write(says[one(int(says.size()))]); break;
                case 4: scene.composing(one(2) ? "か" : ""); break;
                case 5: scene.point(float(one(w)), float(one(h))); scene.press(); scene.release(); break;
                case 6: case 7: {
                    std::vector<Scene::Spot> mine;
                    for (const Scene::Spot &q : scene.spots())
                        if (q.act == Scene::Act::Bottle)
                            mine.push_back(q);
                    if (!mine.empty())
                        scene.act(mine[size_t(one(int(mine.size())))]);
                    break;
                }
                case 8:
                    if (!one(4))
                        scene.resize(300 + one(1700), 200 + one(900));
                    else if (!one(6))
                        scene.shortcut(Qt::Key_Return, Qt::ControlModifier);
                    else if (!one(12))
                        scene.still = !scene.still;
                }
                run(one(20) / 20.);
                opened += scene.things().count(5960);
                if (acts % 40 == 0)
                    picture(w, h, [&] { scene.paint(); });
            }
            std::printf("%d acts, the paper there after %d of them\n", acts, opened);
        } else if (what == "trace") { // how it moves, ten times a second
            for (int i = 0; i < std::lround(v.toDouble() * 10); ++i) {
                run(.1);
                const Glass::Bottle &b = scene.bottle();
                std::printf("%.1f x %.0f y %.0f water %.3f turn %.3f stirs %.2f cork %.2f\n", i * .1, b.x, b.y, b.water, b.turn + 1.5708, b.stirs, b.cork);
            }
        } else if (what == "film") { // NAME,SECONDS,X,Y,W,H: twelve a second, cut out
            const QStringList c = v.split(',');
            for (int i = 0; i < std::lround(c[1].toDouble() * 12); ++i) {
                run(1 / 12.);
                const Picture p = picture(w, h, [&] { scene.paint(); });
                QImage(p.px.data(), w, h, w * 4, QImage::Format_RGBX8888).flipped(Qt::Vertical).copy(c[2].toInt(), c[3].toInt(), c[4].toInt(), c[5].toInt()).save(QString("%1/%2%3.png").arg(a[1], c[0]).arg(i, 3, 10, QChar('0')));
            }
        } else if (what == "hold" || what == "over") { // DX: a hand goes through the water, or the neck, by so many pixels in .4 s
            const Glass::Bottle b = scene.bottle();
            const float dx = v.toFloat(), y = what == "hold" ? b.y + 20 : b.y - b.along * .3f;
            scene.point(b.x - dx * .5f, y);
            run(1 / 60.);
            if (what == "hold")
                scene.press();
            for (int k = 1; k <= 24; ++k)
                scene.point(b.x + dx * (float(k) / 24 - .5f), y), run(1 / 60.);
            if (what == "hold")
                scene.release();
            scene.leave();
        } else if (what == "point")
            scene.point(v.section(',', 0, 0).toFloat(), v.section(',', 1).toFloat());
        else if (what == "leave")
            scene.leave();
        else if (what == "song") {
            invented.to(v.toInt());
            settle();
            settle();
        } else if (what == "light")
            scene.light = true;
        else if (what == "still")
            scene.still = true;
        else if (what == "time") {
            QElapsedTimer t;
            glFinish();
            t.start();
            int k = 0;
            for (; k < v.toDouble() * 60; ++k) {
                scene.advance(1 / 60.);
                picture(w, h, [&] { scene.paint(); });
            }
            std::printf("%.2f ms a picture\n", t.nsecsElapsed() / 1e6 / k);
        }
    }
    for (GLenum e = glGetError(); e; e = glGetError())
        std::printf("the card says %x\n", e);
    scene.close();
}
