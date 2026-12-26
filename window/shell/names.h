#pragma once
#include <cstdint>

class Window;

// What a screen reader finds in a window: everything that does something, by its name and its place.
void giveNames();                   // once
void focused(Window &, int64_t id); // the row in hand is another one
