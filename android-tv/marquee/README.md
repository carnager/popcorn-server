# Marquee for Google TV

Marquee installs as `dev.popcorn.marquee` alongside Cinnamon. It uses its own
account and preferences. Sign in with a Popcorn server URL, username and
password. Include HTTPS for remote servers. A bare host and port use HTTP
for a trusted LAN.

From the Android project directory, with JDK 21 and Android SDK 36 available, run

```sh
./gradlew :marquee:assembleDebug :marquee:testDebugUnitTest :marquee:lintDebug
adb install -r marquee/build/outputs/apk/debug/marquee-debug.apk
```

The locally signed APK includes 32-bit and 64-bit ARM plus x86-64. The debug
task uses release optimization and disables debugging because Android 15
rejects the unoptimized DEX for the shared player composable.

Use left and right for titles, up and down for shelves or grid rows, and
Select to open a title. Back returns to the menu. From the menu, select a
library, My List, search or settings. On a series, choose an episode on the
right and then Play. Select an audio or subtitle preference to cycle options.

Gradle takes the player and server bindings directly from the TV app source
tree at build time. Edit the shared sources there, never in the generated
directory. All navigation and catalogue UI live in this module.
