package dev.popcorn.tv

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

// PlaybackPrefs holds the user's preferred playback languages: Compose state
// backed by SharedPreferences. The detail page reads it to pre-select tracks,
// the settings dialog writes it. Subtitles default to OFF — a sideloaded
// subtitle delays direct-play start, so subs are opt-in.
object PlaybackPrefs {
    const val SUBS_OFF = "off"
    const val TRACK_DEFAULT = "default"

    // Prefix marking a language pick that only accepts a forced track, e.g.
    // "forced:de". Releases usually carry both a full and a forced track per
    // language, and the two are only distinguishable by disposition.
    const val FORCED_PREFIX = "forced:"

    // "" = follow the file's default audio track.
    var audioLang by mutableStateOf("")
        private set

    // SUBS_OFF | TRACK_DEFAULT | a language code.
    var subtitleLang by mutableStateOf(SUBS_OFF)
        private set

    const val ENGINE_MPV = "mpv"
    const val ENGINE_EXO = "exo"

    // Playback engine: libmpv plays (nearly) every file directly; ExoPlayer is
    // the fallback, with the server transcoding what the box can't decode.
    var engine by mutableStateOf(ENGINE_MPV)
        private set

    val useMpv: Boolean get() = engine == ENGINE_MPV

    // mpv-only: audio delay compensates the AV receiver's processing (a
    // property of the setup, so it is remembered); subtitle size likewise.
    var audioDelayMs by mutableStateOf(0)
        private set
    var subtitleScalePercent by mutableStateOf(100)
        private set

    fun setAudioDelay(context: Context, value: Int) {
        audioDelayMs = value
        context.getSharedPreferences("popcorn", Context.MODE_PRIVATE).edit().putInt("prefAudioDelayMs", value).apply()
    }

    fun setSubtitleScale(context: Context, value: Int) {
        subtitleScalePercent = value
        context.getSharedPreferences("popcorn", Context.MODE_PRIVATE).edit().putInt("prefSubScalePercent", value).apply()
    }

    fun load(context: Context) {
        val prefs = context.getSharedPreferences("popcorn", Context.MODE_PRIVATE)
        engine = prefs.getString("prefEngine", ENGINE_MPV) ?: ENGINE_MPV
        audioDelayMs = prefs.getInt("prefAudioDelayMs", 0)
        subtitleScalePercent = prefs.getInt("prefSubScalePercent", 100)
        audioLang = prefs.getString("prefAudioLang", "") ?: ""
        subtitleLang = prefs.getString("prefSubtitleLang", SUBS_OFF) ?: SUBS_OFF
    }

    fun setEngine(context: Context, value: String) {
        engine = value
        context.getSharedPreferences("popcorn", Context.MODE_PRIVATE)
            .edit().putString("prefEngine", value).apply()
    }

    fun setAudio(context: Context, value: String) {
        audioLang = value
        context.getSharedPreferences("popcorn", Context.MODE_PRIVATE)
            .edit().putString("prefAudioLang", value).apply()
    }

    fun setSubtitle(context: Context, value: String) {
        subtitleLang = value
        context.getSharedPreferences("popcorn", Context.MODE_PRIVATE)
            .edit().putString("prefSubtitleLang", value).apply()
    }
}

// normalizeLang folds the common ISO 639-1/639-2 spellings together so "ger",
// "deu" and "de" all match a "de" preference.
fun normalizeLang(value: String): String = when (value.trim().lowercase()) {
    "ger", "deu" -> "de"
    "eng" -> "en"
    "fre", "fra" -> "fr"
    "spa" -> "es"
    "ita" -> "it"
    "jpn" -> "ja"
    "kor" -> "ko"
    else -> value.trim().lowercase()
}

fun langMatches(streamLang: String, preferred: String): Boolean =
    preferred.isNotBlank() && normalizeLang(streamLang) == normalizeLang(preferred)

val prefLanguageChoices = listOf(
    "de" to "Deutsch",
    "en" to "English",
    "fr" to "Français",
    "es" to "Español",
    "it" to "Italiano",
    "ja" to "日本語",
)

// subtitlePrefChoices is the full "Preferred subtitles" menu: off, the file's
// own default, one entry per language, then the same languages restricted to
// forced tracks — picking "Deutsch" for a foreign-language film should not
// silently land on the near-empty forced sibling, so the two are separate.
val subtitlePrefChoices: List<Pair<String, String>> = listOf(
    PlaybackPrefs.SUBS_OFF to "Off",
    PlaybackPrefs.TRACK_DEFAULT to "Track default",
) + prefLanguageChoices + prefLanguageChoices.map { (code, label) ->
    PlaybackPrefs.FORCED_PREFIX + code to "$label (forced)"
}

private val negatedForced = Regex("""(non[-_ ]?|un)forced""", RegexOption.IGNORE_CASE)

// looksForced answers "is this the signs-only track?" for track *selection*.
// The disposition alone is not enough: plenty of releases say so only in the
// title ("Forced Subs", "German (Forced)", "en_Forced"), because a muxer does
// not set the flag unless it is told to. Plenty of others set the flag and
// leave the title silent, so both signals count.
//
// Matching an ExoPlayer format is a different question and must keep using the
// raw disposition — there it is compared against the container's own flag.
fun StreamInfo.looksForced(): Boolean {
    if (forced) return true
    return title.contains("forced", ignoreCase = true) && !negatedForced.containsMatchIn(title)
}

// preferredAudioIndex picks the preferred-language audio track, else the
// file's default, else the first.
fun preferredAudioIndex(audios: List<StreamInfo>, preferred: String = PlaybackPrefs.audioLang): Int? {
    return (audios.firstOrNull { langMatches(it.language, preferred) }
        ?: audios.firstOrNull { it.default }
        ?: audios.firstOrNull())?.index
}

// preferredSubtitleIndex resolves the stored preference against a file's
// subtitle tracks. A forced pick never falls back to the full track; a plain
// language pick prefers the full track but takes a forced one over nothing.
fun preferredSubtitleIndex(subtitles: List<StreamInfo>, preferred: String = PlaybackPrefs.subtitleLang): Int? {
    if (preferred == PlaybackPrefs.SUBS_OFF) return null
    if (preferred == PlaybackPrefs.TRACK_DEFAULT) return subtitles.firstOrNull { it.default }?.index
    val forcedOnly = preferred.startsWith(PlaybackPrefs.FORCED_PREFIX)
    val lang = preferred.removePrefix(PlaybackPrefs.FORCED_PREFIX)
    val matches = subtitles.filter { langMatches(it.language, lang) }
    if (forcedOnly) return matches.firstOrNull { it.looksForced() }?.index
    return (matches.firstOrNull { !it.looksForced() } ?: matches.firstOrNull())?.index
}
