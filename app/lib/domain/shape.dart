/// Reducing an unmatched line to the shape it shares with the other lines like
/// it. A port of backend/domain/shape.go.
///
/// The whole value of a fall-through list is that forty thousand unmatched
/// lines turn out to be six shapes. The reduction has to be explainable on
/// paper, because a reader has to be able to look at a shape and know which
/// lines produced it, so it is four rules and no more:
///
///  1. every run of decimal digits becomes `#`;
///  2. every double-quoted run becomes `"…"`;
///  3. every run of whitespace becomes one space, and the ends are trimmed;
///  4. what is left is cut to maxChars characters, with `…` marking the cut.
///
/// Nothing here tries to be clever about addresses, timestamps or paths. Rule 1
/// turns 10.0.0.7 into #.#.#.# and 2026-09-16T10:00:01 into #-#-#T#:#:# on its
/// own, which is enough to group them and simple enough to predict.
///
/// The cost is stated rather than hidden: two genuinely different messages that
/// reduce to the same shape are counted together, and the finding says so.
library;

/// The shipped default, used when a caller passes nothing usable.
const int defaultShapeChars = 160;

String normaliseShape(String line, int maxChars) {
  if (maxChars <= 0) {
    maxChars = defaultShapeChars;
  }
  final b = StringBuffer();
  var inQuote = false;
  var lastWasDigit = false;
  var lastWasSpace = false;

  for (var i = 0; i < line.length; i++) {
    final c = line[i];
    if (inQuote) {
      if (c == '"') {
        b.write('…"');
        inQuote = false;
      }
      continue;
    }
    final code = line.codeUnitAt(i);
    if (c == '"') {
      b.write('"');
      inQuote = true;
      lastWasDigit = false;
      lastWasSpace = false;
    } else if (code >= 0x30 && code <= 0x39) {
      if (!lastWasDigit) {
        b.write('#');
      }
      lastWasDigit = true;
      lastWasSpace = false;
    } else if (c == ' ' ||
        c == '\t' ||
        c == '\v' ||
        c == '\f' ||
        c == '\r') {
      if (!lastWasSpace) {
        b.write(' ');
      }
      lastWasDigit = false;
      lastWasSpace = true;
    } else {
      b.write(c);
      lastWasDigit = false;
      lastWasSpace = false;
    }
  }
  if (inQuote) {
    // A quote that never closes: say so rather than swallow the rest of the
    // line, so the shape a reader sees still shows where it stopped.
    b.write('…');
  }
  return truncateRunes(b.toString().trim(), maxChars);
}

/// Cuts [s] to at most [n] characters, marking the cut.
String truncateRunes(String s, int n) {
  if (n <= 0) {
    return '';
  }
  final runes = s.runes.toList();
  if (runes.length <= n) {
    return s;
  }
  return '${String.fromCharCodes(runes.take(n))}…';
}
