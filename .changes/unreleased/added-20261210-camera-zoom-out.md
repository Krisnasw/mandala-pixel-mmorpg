---
kind: Added
---
Camera zoom-out. The mouse wheel, pinch and Settings > Camera now go two steps wider than Standard (Wider, Widest), each one whole pixel scale smaller so pixels stay crisp, and the 1280x720 view limit no longer applies when zoomed out. Standard stays the default. The server now sends monsters and players up to 2350 px away (was 1600) so the far corners of the widest view are filled; busy zones cost the server somewhat more per player. Client files `src/app.js`, `site/app/app.js` changed together.
