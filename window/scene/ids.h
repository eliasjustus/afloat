#pragma once
#include <QString>
#include <cstdint>

// What lies in the river goes by numbers. The song's own ones differ at home and beside a list (+ aside), so that they go
// down here and come up there; only the cover swims. A row has up to eight parts: its picture, its name, its heart, what adds
// it or takes it away, what stands below or beside its name, the name's second line, and a sign that it plays or, on a page where it can't, the one that gives it to a list.
constexpr int64_t coverId = 1000, heartId = 1100, elapsedId = 1101, lengthId = 1102, verseId = 1103, onId = 1104, markId = 1106, handId = 1107, signId = 1110, volumeId = 1115, speakerId = 1118, aside = 40,
                  searchId = 1200, gearId = 1201, typedId = 1202, outId = 1203, headId = 1204, aboutId = 1205, allId = 1206, noteId = 1211, goneId = 1212, readsId = 1213, waitsId = 1219, offerId = 1214, wrongId = 1218, fieldId = 1220, fieldCaretId = 1221, playsId = 1222, brandId = 1229,
                  whoId = 1230, addsId = 1240, pressId = 1250, noteMoreId = 1260, headsId = 1270, rejoinId = 1299, largeId = 1298, originId = 1228, saidId = 1300, wayId = 1390, allGiveId = 1192, penId = 1193, binId = 1194, nameCaretId = 1195, doneId = 1197, plusId = 1397, freshId = 1395, undoId = 1396, giveId = 1150, peekId = 1400, peekNameId = 1900, titleId = 2000, flyingId = 5000, afloatId = 5900, bottleSignId = 5940, bottleId = 5950, sungId = 6000, rowId = int64_t(1) << 50;
enum Part { Picture_, Name, Heart, More, Below, Second, Plays, Gives };
inline bool isRow(int64_t id) { return id >= rowId; }
inline bool isBelow(int64_t id) { return id < 0; } // a large cover below a list
enum class Place;
int64_t rowOf(Place, const QString &what, int again); // of what a place's row is
