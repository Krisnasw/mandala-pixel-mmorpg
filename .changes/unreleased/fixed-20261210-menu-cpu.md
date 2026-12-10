---
kind: Fixed
---
Sign-in and character select no longer keep drawing the hidden title scene behind their backdrops: CPU use on those screens drops from about 40% of a core to under 2%. Their backdrops are now WebP (about 150 KB and 80 KB instead of 1.5 MB and 1.3 MB), and the logo is smaller. (Changed in `src/app.js` and the served `site/app/app.js`.)
