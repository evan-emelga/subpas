# Design

Mode: operate. Dials: energy 1, rhythm 2, motion 1.

| Decision | Reason |
|---|---|
| One column, one main action for each state | The user does this task once per movie and must not learn the window. |
| Main button is a dark bar with yellow letters | It looks like a classic movie subtitle. In the dark theme the two colors change places, so that the button stays the strongest element. Yellow appears only on the main action and on the progress. |
| Film strip: one bar for the full film, from start to end | The same bar shows the progress, the subtitle lines, and the check points at their real times. It is the only graphic. |
| Subtitle list: one row for each release, with what it shares with the movie file | The user compares only the names. "Same as your movie file: BluRay, 2160p" says why a row is at the top. One click takes the subtitle and matches it. |
| Update button in the header, version in the bottom corner | They are always in the same place, and they do not move the task. |
| Cool neutral colors with a teal tint | They keep the yellow clear and are calm next to a dark video player. |
| Light and dark theme from the computer | The user works in daylight and in the evening. |
| System font, 17 px base | The text looks familiar, needs no font files, and is easy to read from a distance. |
| Radius 10 px for the file box, 8 px for buttons, 3 px for the strip | Large surfaces are softer, and the strip shows exact positions. |
| No shadows, no icons in the window | Labels are clearer than icons, and nothing floats above the page. |
| Motion only on the progress and on focus | Movement always means that something changed. |

Colors (light / dark):

| Token | Light | Dark |
|---|---|---|
| ground | `#eef2f3` | `#0f1b20` |
| surface | `#ffffff` | `#17272e` |
| ink | `#10272f` | `#e8eff1` |
| quiet ink | `#4a6069` | `#a3b6bd` |
| line | `#c6d2d6` | `#34484f` |
| subtitle yellow | `#ffdc5e` | `#ffdc5e` |
| problem | `#a8321a` | `#ff9d85` |
