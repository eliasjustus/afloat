#include "signs.h"
#include <QFont>
#include <QPolygonF>
#include <QTransform>
#include <algorithm>
#include <array>
#include <cmath>

namespace signs {
namespace {

QPolygonF box(qreal x, qreal y, qreal w, qreal h) { return {{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}; }
void add(QPainterPath &to, const QPolygonF &p)
{
    QPainterPath one;
    one.addPolygon(p);
    one.closeSubpath();
    to = to.united(one);
}
template <class Way> QPolygonF pen(Way way, qreal thin, qreal thick, int steps = 80)
{
    QPolygonF left, right;
    for (int i = 0; i <= steps; ++i) {
        const qreal u = qreal(i) / steps;
        const QPointF at = way(u), d = way(std::min(1., u + .004)) - way(std::max(0., u - .004));
        const qreal l = std::max(1e-9, std::hypot(d.x(), d.y())), down = d.y() / l;
        const qreal half = (thin + (thick - thin) * down * down) / 2;
        const QPointF across(d.y() / l * half, -d.x() / l * half);
        left << at + across;
        right.prepend(at - across);
    }
    return left + right;
}
QPolygonF head(qreal x, qreal y) { return {{x, y - 6.5}, {x + 12, y - .9}, {x + 12, y + .9}, {x, y + 6.5}}; }

std::array<QPolygonF, 2> wedge(qreal w, qreal h)
{
    const qreal l = -w * .42, r = l + w, cut = h * .045, m = l + w * .36, at = h / 2 + (cut - h / 2) * .36;
    return {QPolygonF{{l, -h / 2}, {m + .4, -at}, {m + .4, at}, {l, h / 2}}, QPolygonF{{m, -at}, {r, -cut}, {r, cut}, {m, at}}};
}
QPainterPath cut(Sign what)
{
    QPainterPath p;
    const auto turned = [](qreal r, qreal a, QPointF c = {}) { return c + QPointF(std::cos(a) * r, std::sin(a) * r); };
    // The large ones are drawn round the middle, 48 to the box; the small ones in a box of 24.
    const auto large = [&] { return QTransform(.5, 0, 0, .5, 12, 12).map(p); };
    switch (what) {
    case Play:
        p.setFillRule(Qt::WindingFill);
        for (const auto &part : wedge(44, 48)) {
            p.addPolygon(part);
            p.closeSubpath();
        }
        return large();
    case Pause:
        p.addPolygon(box(-14.3, -24, 9.4, 48));
        p.addPolygon(box(4.9, -24, 9.4, 48));
        return large();
    case Next:
    case Previous:
        for (const auto &part : wedge(23, 26))
            add(p, part.translated(-3, 0));
        add(p, box(12.8, -13, 3.4, 26));
        if (what == Previous)
            p = QTransform(-1, 0, 0, 1, 0, 0).map(p);
        return large();
    case Shuffle:
        for (const int side : {1, -1}) {
            const auto way = [side](qreal u) {
                const qreal t = std::clamp((u - .13) / .74, 0., 1.);
                return QPointF(-23 + u * 34, -side * 8.5 * std::cos(M_PI * t * t * (3 - 2 * t)));
            };
            add(p, pen(way, side > 0 ? 2.8 : 2.6, side > 0 ? 10.6 : 2.6));
            add(p, head(10.4, side * 8.5));
        }
        return large();
    case Repeat:
    case RepeatOne: {
        const qreal from = -.06 * M_PI, to = 1.47 * M_PI;
        add(p, pen([&](qreal u) { return turned(15.5, from + (to - from) * u); }, 2, 6.6, 120));
        add(p, head(turned(15.5, to).x() - .4, turned(15.5, to).y()));
        if (what == RepeatOne) { // the title's own figure
            QFont face(QStringLiteral("IBM Plex Serif"));
            face.setStyleHint(QFont::Serif);
            face.setPixelSize(72);
            face.setWeight(QFont::DemiBold);
            QPainterPath one;
            one.addText(0, 0, face, QStringLiteral("1"));
            const QRectF b = one.boundingRect();
            if (!b.isEmpty()) {
                const qreal k = 12.6 / b.height();
                p.addPath(QTransform(k, 0, 0, k, -b.center().x() * k, -b.center().y() * k + .1).map(one));
            }
        }
        return large();
    }
    case Heart:
    case Liked: {
        const auto heart = [](qreal x, qreal y, qreal kx, qreal k) {
            QPainterPath h;
            const auto at = [&](qreal a, qreal b) { return QPointF(x + a * kx, y + b * k); };
            h.moveTo(at(0, 10.8));
            h.cubicTo(at(-3, 7.4), at(-12.6, 1.4), at(-12.6, -4.6));
            h.cubicTo(at(-12.6, -8.8), at(-9.6, -11.2), at(-6.3, -11.2));
            h.cubicTo(at(-3.4, -11.2), at(-1.2, -9.6), at(0, -7));
            h.cubicTo(at(1.2, -9.6), at(3.4, -11.2), at(6.3, -11.2));
            h.cubicTo(at(9.6, -11.2), at(12.6, -8.8), at(12.6, -4.6));
            h.cubicTo(at(12.6, 1.4), at(3, 7.4), at(0, 10.8));
            h.closeSubpath();
            return h;
        };
        p = heart(0, 0, 1, 1);
        if (what == Heart)
            p = p.subtracted(heart(1.25, -.45, .765, .70));
        return QTransform(24 / 26., 0, 0, 24 / 26., 12, 12).map(p);
    }
    case Volume:
    case Muted:
        add(p, {{1.5, 8.6}, {6, 8.6}, {12.6, 2.6}, {12.6, 21.4}, {6, 15.4}, {1.5, 15.4}});
        if (what == Volume) {
            for (const auto &[r, thick] : {std::pair{5., 2.6}, std::pair{9.2, 3.}})
                add(p, pen([&, r = r](qreal u) { return turned(r, -.86 + 1.72 * u, {12.6, 12}); }, 1, thick, 40));
        } else {
            add(p, {{14.8, 7.6}, {17.7, 7.6}, {23.4, 16.4}, {20.5, 16.4}});
            add(p, {{21.9, 7.6}, {23.2, 7.6}, {16.1, 16.4}, {14.8, 16.4}});
        }
        return p;
    case Settings: // two sliders
        for (const auto &[y, x] : {std::pair{7., 15.}, std::pair{17., 6.4}}) {
            add(p, box(1.5, y - .95, x - 3.7, 1.9));
            add(p, box(x - .6, y - 4.6, 3.9, 9.2));
            add(p, box(x + 4.9, y - .95, 17.6 - x, 1.9));
        }
        return p;
    case Search: {
        QPainterPath ring, inside;
        ring.addEllipse(QPointF(10, 10), 8.2, 8.2);
        inside.addEllipse(QPointF(10, 10), 5, 6.8);
        p = ring;
        add(p, {{14.1, 16.7}, {16.7, 14.1}, {23, 20.4}, {20.4, 23}});
        return p.subtracted(inside);
    }
    case Back:
        add(p, {{16.6, 3}, {16.6, 6}, {9.9, 12}, {18.2, 19.4}, {18.2, 21.6}, {14.4, 21.6}, {5.2, 12.9}, {5.2, 11.4}, {14.8, 3}});
        return p;
    case More: // a cross, and a stroke
        add(p, box(11.05, 4, 1.9, 16));
        [[fallthrough]];
    case Less:
        add(p, box(4, 11.05, 16, 1.9));
        return p;
    case Words: // lines of a verse
        add(p, box(1, 4.4, 20, 2.8));
        add(p, box(1, 10.4, 12, 2.8));
        add(p, box(1, 16.4, 16, 2.8));
        return p;
    case Give: // the lines of a list, and one more
        add(p, box(1, 4.4, 20, 2.4));
        add(p, box(1, 10.8, 11, 2.4));
        add(p, box(1, 17.2, 8, 2.4));
        add(p, box(17.05, 10.6, 1.9, 11.4));
        add(p, box(12.3, 15.35, 11.4, 1.9));
        return p;
    case Pen:
        add(p, {{2.2, 21.8}, {3.9, 15.7}, {8.3, 20.1}});
        add(p, {{5, 14.4}, {15.6, 3.8}, {20.2, 8.4}, {9.6, 19}});
        add(p, {{16.8, 2.6}, {18, 1.6}, {22.4, 6}, {21.4, 7.2}});
        return p;
    case Done:
        add(p, {{2.6, 12.6}, {6.4, 10}, {10.2, 15.6}, {20.4, 3.2}, {21.6, 4.2}, {10.8, 20.8}, {9.2, 20.8}});
        return p;
    case Bin: {
        add(p, box(2.6, 4.6, 18.8, 2.2));
        add(p, box(8.6, 1.8, 6.8, 1.7));
        QPainterPath in;
        add(p, {{4.8, 8.4}, {19.2, 8.4}, {17.8, 22.4}, {6.2, 22.4}});
        add(in, {{8.4, 10.2}, {11, 10.2}, {11, 20.6}, {9.2, 20.6}});
        add(in, {{13, 10.2}, {15.6, 10.2}, {14.8, 20.6}, {13, 20.6}});
        return p.subtracted(in);
    }
    case Grip: // up and down
        add(p, {{12, 1.4}, {17.6, 8}, {15.4, 9}, {12, 5.8}, {8.6, 9}, {6.4, 8}});
        add(p, {{12, 22.6}, {17.6, 16}, {15.4, 15}, {12, 18.2}, {8.6, 15}, {6.4, 16}});
        return p;
    case Bottle: // on the water, its neck up
    case Letter: { // with something in it
        p.moveTo(-11.6, -2.9);
        p.quadTo(-11.6, -3.9, -10.6, -3.9);
        p.lineTo(-.6, -3.9);
        p.cubicTo(2.2, -3.9, 2.0, -1.35, 4.6, -1.35);
        p.lineTo(8.2, -1.35);
        p.lineTo(8.2, 1.35);
        p.lineTo(4.6, 1.35);
        p.cubicTo(2.0, 1.35, 2.2, 3.9, -.6, 3.9);
        p.lineTo(-10.6, 3.9);
        p.quadTo(-11.6, 3.9, -11.6, 2.9);
        p.closeSubpath();
        if (what == Letter) {
            QPainterPath in;
            in.addRect(box(-9, -1.15, 7.8, 2.3).boundingRect());
            p = p.subtracted(in);
        }
        add(p, box(9.4, -1.9, 2.2, 3.8));
        QTransform t;
        t.translate(12, 12);
        t.rotate(-34);
        return t.map(p);
    }
    }
    return p;
}

} // namespace

const QPainterPath &path(Sign what)
{
    static const auto all = [] {
        std::array<QPainterPath, Grip + 1> made;
        for (size_t i = 0; i < made.size(); ++i)
            made[i] = cut(Sign(i));
        return made;
    }();
    return all[what];
}

} // namespace signs
