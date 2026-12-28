#pragma once
#include <cstdint>

class QString;
class Window;

// What a screen reader finds in a window: everything that does something, by its name and its place.
void giveNames();                   // once
void focused(Window &, int64_t id); // the row in hand is another one
void speaks(Window &, const QString &);  // is read out, wherever the hand is
