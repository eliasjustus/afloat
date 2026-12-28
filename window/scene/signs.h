#pragma once
#include <QPainterPath>

// The signs one presses, cut like the letters of the titles: thick where a pen runs down, thin where it runs across, flat
// ends. Taken over from the player before Afloat. Each lies in a square of 24.
namespace signs {
enum Sign { Play, Pause, Next, Previous, Shuffle, Repeat, RepeatOne, Heart, Liked, Volume, Muted, Settings, Search, Back, More, Less, Words, Bottle, Letter, Give, Pen, Done, Bin, Grip }; // the last one: signs.cpp has as many
const QPainterPath &path(Sign);
}
