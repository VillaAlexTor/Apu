package app.apu.familia.limits

// Portable suggestions contain only timing. They are public, never proof of
// identity, a device command or a replacement for explicit local acceptance.
internal object RuleCode {
    private const val ALPHABET = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
    private const val BASE = 1441L
    private const val VERSION = 1L shl 39

    fun read(input: String): Rule? {
        val code = input.filterNot { it.isWhitespace() || it == '-' }.uppercase()
        if (code.length != 9 || code.any { it !in ALPHABET }) return null
        var payload = 0L
        var check = 0
        for (c in code.take(8)) {
            val digit = ALPHABET.indexOf(c)
            payload = payload * 32 + digit
            check = (check * 3 + digit) % 32
        }
        if (code.last() != ALPHABET[check] || payload < VERSION) return null
        payload -= VERSION
        fun readPart(): Int {
            val part = (payload % BASE).toInt()
            payload /= BASE
            return part
        }
        val end = readPart()
        val start = readPart()
        val minutes = readPart().takeIf { it > 0 }
        val days = payload.toInt()
        if (days !in 1..EVERY_DAY || (start == 0) != (end == 0)) return null
        if (start == 0 && minutes == null || start != 0 && start == end) return null
        return Rule(minutes, days, if (start == 0) null else Rest(start - 1, end - 1))
    }
}
