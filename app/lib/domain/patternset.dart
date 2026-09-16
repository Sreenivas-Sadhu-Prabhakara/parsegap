/// Reading a pattern set, and refusing to pretend it is something it is not.
///
/// A port of backend/domain/patternset.go. The honest input is an ORDERED
/// PATTERN SET evaluated first-match-wins: a list of grok expressions, tried in
/// order, the first that matches a line winning it. That is what a single grok
/// filter does, because break_on_match defaults to true.
///
/// It is not a pipeline. A real configuration can branch on a condition, hold
/// several grok filters, run dissect, turn break_on_match off, or rewrite the
/// line with another filter before grok sees it. None of that is modelled here,
/// and modelling it badly would be worse than not modelling it: ignoring a
/// conditional systematically OVERSTATES coverage, because patterns that would
/// never be reached at runtime get counted as live. So this reader is
/// conservative and loud.
library;

import 'codes.dart';
import 'expand.dart';

/// Which of the two shapes a pattern set was written in.
enum SetForm {
  /// One expression per line, with `#` comments.
  list('list'),

  /// A Logstash configuration fragment.
  logstash('logstash');

  const SetForm(this.wire);

  final String wire;
}

/// One expression of the ordered set, with where it was written.
class PatternEntry {
  const PatternEntry({
    required this.index,
    required this.expression,
    required this.line,
  });

  /// The 1-based position in the order they are tried.
  final int index;

  /// The expression exactly as the user wrote it, after the configuration's own
  /// string escaping has been undone.
  final String expression;

  /// The line of the user's file it was written on.
  final int line;
}

/// One observation about the shape of the configuration.
class ConfigNote {
  const ConfigNote({
    required this.code,
    required this.line,
    required this.detail,
    required this.excerpt,
  });

  final String code;
  final int line;
  final String detail;
  final String excerpt;
}

/// What the reader made of the user's file.
class PatternSet {
  PatternSet({
    required this.form,
    required this.name,
    required this.entries,
    required this.definitions,
    required this.definitionLines,
    required this.sourceFields,
    required this.notes,
  });

  final SetForm form;
  final String name;
  final List<PatternEntry> entries;

  /// Patterns the configuration defined inline, through the grok filter's
  /// pattern_definitions setting. They are layered over the shipped library for
  /// this run only and are never written to the corpus.
  final Map<String, String> definitions;
  final Map<String, int> definitionLines;

  /// The event fields the grok filter matches against. The list form names
  /// none.
  final List<String> sourceFields;

  /// Every reason this set is or is not the ordered list this app evaluates.
  final List<ConfigNote> notes;

  /// Whether the set can be evaluated as an ordered, first-match-wins list.
  bool get modelled => !notes.any((n) => isUnmodelledCode(n.code));
}

/// Reads a pattern set out of text. The form is detected rather than declared.
PatternSet parsePatternSet(String src, String name) {
  if (_looksLikeLogstash(src)) {
    return _parseLogstash(src, name);
  }
  return _parseList(src, name);
}

/// Breaks a log or a pattern set into its lines, keeping the line numbers a
/// reader would count in an editor.
List<String> splitLines(String src) {
  if (src.isEmpty) {
    return <String>[];
  }
  final normalised = src.replaceAll('\r\n', '\n').replaceAll('\r', '\n');
  final lines = normalised.split('\n');
  if (lines.isNotEmpty && lines.last.isEmpty) {
    lines.removeLast();
  }
  return lines;
}

PatternSet _parseList(String src, String name) {
  final entries = <PatternEntry>[];
  final lines = splitLines(src);
  for (var i = 0; i < lines.length; i++) {
    final trimmed = lines[i].trim();
    if (trimmed.isEmpty || trimmed.startsWith('#')) {
      continue;
    }
    entries.add(PatternEntry(
      index: entries.length + 1,
      expression: trimmed,
      line: i + 1,
    ));
  }
  return PatternSet(
    form: SetForm.list,
    name: name,
    entries: entries,
    definitions: <String, String>{},
    definitionLines: <String, int>{},
    sourceFields: <String>[],
    notes: <ConfigNote>[],
  );
}

// --- the configuration reader ----------------------------------------------

enum _Kind { word, string, punct, arrow }

class _Token {
  const _Token(this.kind, this.text, this.line);

  final _Kind kind;
  final String text;
  final int line;
}

/// Whether the text is a configuration fragment rather than a list of
/// expressions.
///
/// Three pieces of evidence, all outside a string: a `grok {` block anywhere, a
/// section header at the top level, or a plugin block holding a `=>`. A
/// configuration with no grok filter in it is still a configuration, and
/// reading it as one expression per line would turn `filter {` and `}` into
/// patterns and hand the result a coverage percentage.
bool _looksLikeLogstash(String src) {
  final toks = _tokenise(src);
  var depth = 0;
  for (var i = 0; i < toks.length; i++) {
    final t = toks[i];
    if (t.kind == _Kind.punct) {
      if (t.text == '{') {
        depth++;
      } else if (t.text == '}' && depth > 0) {
        depth--;
      }
      continue;
    }
    if (t.kind != _Kind.word ||
        i + 1 >= toks.length ||
        toks[i + 1].kind != _Kind.punct ||
        toks[i + 1].text != '{') {
      continue;
    }
    if (t.text == 'grok') {
      return true;
    }
    if (depth == 0 && _isSectionWord(t.text)) {
      return true;
    }
    if (depth <= 1 && _isPluginWord(t.text) && _blockHasSetting(toks, i + 1)) {
      return true;
    }
  }
  return false;
}

bool _isSectionWord(String word) =>
    word == 'input' || word == 'filter' || word == 'output';

/// Plugin names are lower case with underscores and digits. Anything else
/// carrying a brace after it is a piece of a regular expression, not a plugin.
bool _isPluginWord(String word) {
  if (word.isEmpty) {
    return false;
  }
  return RegExp(r'^[a-z][a-z0-9_]*$').hasMatch(word);
}

bool _blockHasSetting(List<_Token> toks, int open) {
  var depth = 0;
  for (var i = open; i < toks.length; i++) {
    final t = toks[i];
    if (t.kind == _Kind.arrow && depth > 0) {
      return true;
    }
    if (t.kind != _Kind.punct) {
      continue;
    }
    if (t.text == '{') {
      depth++;
    } else if (t.text == '}') {
      depth--;
      if (depth <= 0) {
        return false;
      }
    }
  }
  return false;
}

bool _isConfigBreak(String c) =>
    c == ' ' ||
    c == '\t' ||
    c == '\r' ||
    c == '\n' ||
    c == '#' ||
    c == '"' ||
    c == "'" ||
    c == '{' ||
    c == '}' ||
    c == '[' ||
    c == ']' ||
    c == ',' ||
    c == '=';

List<_Token> _tokenise(String src) {
  final out = <_Token>[];
  var line = 1;
  var i = 0;
  while (i < src.length) {
    final c = src[i];
    if (c == '\n') {
      line++;
      i++;
    } else if (c == ' ' || c == '\t' || c == '\r') {
      i++;
    } else if (c == '#') {
      while (i < src.length && src[i] != '\n') {
        i++;
      }
    } else if (c == '"' || c == "'") {
      final read = _readConfigString(src.substring(i));
      out.add(_Token(_Kind.string, read.value, line));
      line += read.lines;
      i += read.width;
    } else if (c == '=' && i + 1 < src.length && src[i + 1] == '>') {
      out.add(_Token(_Kind.arrow, '=>', line));
      i += 2;
    } else if ('{}[],'.contains(c)) {
      out.add(_Token(_Kind.punct, c, line));
      i++;
    } else {
      var j = i;
      while (j < src.length && !_isConfigBreak(src[j])) {
        j++;
      }
      if (j == i) {
        j++;
      }
      out.add(_Token(_Kind.word, src.substring(i, j), line));
      i = j;
    }
  }
  return out;
}

class _StringRead {
  const _StringRead(this.value, this.width, this.lines);

  final String value;
  final int width;
  final int lines;
}

/// Reads one quoted string the way Logstash reads one.
///
/// A backslash before the closing quote does not end the string, and the value
/// is the text between the quotes exactly as written. Both are upstream:
/// the grammar is `'"' ( '\"' / !'"' . )* '"'`, and AST::String#compile
/// processes `\\ \" \' \n \r \t \0` only when `config.support_escapes` is on,
/// which it is not by default (logstash v8.15.0: grammar.treetop, config_ast.rb,
/// docs/static/settings-file.asciidoc). Unescaping anyway would mean testing a
/// different regular expression from the one a default Logstash compiles.
_StringRead _readConfigString(String src) {
  final quote = src[0];
  final b = StringBuffer();
  var lines = 0;
  var i = 1;
  while (i < src.length) {
    final c = src[i];
    if (c == r'\' && i + 1 < src.length) {
      final next = src[i + 1];
      // Both bytes, verbatim. The pair is consumed together only so that a
      // backslash-quote does not end the string.
      b.write(r'\');
      b.write(next);
      if (next == '\n') {
        lines++;
      }
      i += 2;
      continue;
    }
    if (c == quote) {
      return _StringRead(b.toString(), i + 1, lines);
    }
    if (c == '\n') {
      lines++;
    }
    b.write(c);
    i++;
  }
  return _StringRead(b.toString(), src.length, lines);
}

class _Builder {
  final entries = <PatternEntry>[];
  final notes = <ConfigNote>[];
  final definitions = <String, String>{};
  final definitionLines = <String, int>{};
  final sourceFields = <String>[];

  void note(String code, int line, String detail, String excerpt) {
    notes.add(ConfigNote(code: code, line: line, detail: detail, excerpt: excerpt));
  }

  void addEntry(_Token t) {
    entries.add(PatternEntry(
      index: entries.length + 1,
      expression: t.text,
      line: t.line,
    ));
  }

  void addSourceField(String field) {
    if (!sourceFields.contains(field)) {
      sourceFields.add(field);
    }
  }
}

PatternSet _parseLogstash(String src, String name) {
  final b = _Builder();
  final toks = _tokenise(src);

  // The section the walk is inside decides whether a plugin block is a filter.
  // A `beats` input and an `elasticsearch` output are not filters and cannot
  // rewrite a line between filters, so calling them filters would be false and
  // would withhold the coverage figure from an ordinary complete pipeline.
  final sections = <_Section>[];
  String inside() => sections.isEmpty ? '' : sections.last.name;

  var grokBlocks = 0;
  var i = 0;
  while (i < toks.length) {
    while (sections.isNotEmpty && i >= sections.last.end) {
      sections.removeLast();
    }
    final t = toks[i];
    if (t.kind == _Kind.word &&
        (t.text == 'if' || t.text == 'else' || t.text == 'elsif')) {
      b.note(codeConfigConditional, t.line,
          'the configuration branches at "${t.text}"', '');
      i++;
      continue;
    }
    if (t.kind == _Kind.word &&
        i + 1 < toks.length &&
        toks[i + 1].kind == _Kind.punct &&
        toks[i + 1].text == '{') {
      final blockName = t.text;
      if (blockName == 'filter' ||
          blockName == 'input' ||
          blockName == 'output' ||
          blockName == 'codec') {
        sections.add(_Section(
            blockName, _bracketed(toks, i + 1, '{', '}').next));
        i += 2;
        continue;
      }
      final block = _bracketed(toks, i + 1, '{', '}');
      if (blockName == 'grok') {
        grokBlocks++;
        if (grokBlocks == 1) {
          _readGrokBlock(b, block.body);
        } else {
          b.note(codeConfigSecondGrok, t.line,
              'this is grok filter number $grokBlocks in the file; only the first was read', '');
        }
      } else {
        final where = inside();
        if (where == 'filter' || where == '') {
          b.note(codeConfigOtherFilter, t.line,
              'the filter "$blockName" sits in the same configuration', '');
        }
      }
      i = block.next;
      continue;
    }
    i++;
  }

  if (grokBlocks == 0) {
    b.note(codeConfigUnreadable, 1,
        'the text reads as a configuration fragment but holds no grok filter this reader could find',
        '');
  }
  if (b.sourceFields.length > 1) {
    final sorted = <String>[...b.sourceFields]..sort();
    b.note(codeConfigSecondField, 1,
        'the grok filter matches against ${sorted.join(', ')}', '');
  }

  return PatternSet(
    form: SetForm.logstash,
    name: name,
    entries: b.entries,
    definitions: b.definitions,
    definitionLines: b.definitionLines,
    sourceFields: b.sourceFields,
    notes: b.notes,
  );
}

class _Section {
  const _Section(this.name, this.end);

  final String name;
  final int end;
}

class _Bracketed {
  const _Bracketed(this.body, this.next);

  final List<_Token> body;
  final int next;
}

_Bracketed _bracketed(
    List<_Token> toks, int open, String opener, String closer) {
  var depth = 0;
  final body = <_Token>[];
  for (var i = open; i < toks.length; i++) {
    if (toks[i].kind == _Kind.punct && toks[i].text == opener) {
      depth++;
      if (depth == 1) {
        continue;
      }
    }
    if (toks[i].kind == _Kind.punct && toks[i].text == closer) {
      depth--;
      if (depth == 0) {
        return _Bracketed(body, i + 1);
      }
    }
    body.add(toks[i]);
  }
  return _Bracketed(body, toks.length);
}

int _skipValue(List<_Token> toks, int at) {
  if (at >= toks.length) {
    return toks.length;
  }
  if (toks[at].kind == _Kind.punct && toks[at].text == '{') {
    return _bracketed(toks, at, '{', '}').next;
  }
  if (toks[at].kind == _Kind.punct && toks[at].text == '[') {
    return _bracketed(toks, at, '[', ']').next;
  }
  return at + 1;
}

void _readGrokBlock(_Builder b, List<_Token> body) {
  var i = 0;
  while (i < body.length) {
    final t = body[i];
    if (t.kind != _Kind.word ||
        i + 1 >= body.length ||
        body[i + 1].kind != _Kind.arrow) {
      i++;
      continue;
    }
    final key = t.text;
    final valueStart = i + 2;
    if (valueStart >= body.length) {
      b.note(codeConfigUnreadable, t.line, 'the setting "$key" has no value', '');
      return;
    }
    switch (key) {
      case 'match':
        i = _readMatch(b, body, valueStart);
      case 'pattern_definitions':
        i = _readDefinitions(b, body, valueStart);
      case 'break_on_match':
        final v = body[valueStart];
        if (v.text.replaceAll('"', '').replaceAll("'", '').toLowerCase() ==
            'false') {
          b.note(codeConfigBreakOnMatch, v.line,
              'break_on_match is false, so every pattern is tried against every line', '');
        }
        i = valueStart + 1;
      case 'patterns_dir':
        b.note(codeConfigPatternsDir, body[valueStart].line,
            'patterns_dir names definitions this app has not been given',
            body[valueStart].text);
        i = _skipValue(body, valueStart);
      default:
        i = _skipValue(body, valueStart);
    }
  }
}

int _readMatch(_Builder b, List<_Token> body, int at) {
  final t = body[at];
  if (t.kind == _Kind.punct && t.text == '{') {
    final inner = _bracketed(body, at, '{', '}');
    _readMatchHash(b, inner.body);
    return inner.next;
  }
  if (t.kind == _Kind.punct && t.text == '[') {
    final inner = _bracketed(body, at, '[', ']');
    _readMatchFlatArray(b, inner.body);
    return inner.next;
  }
  b.note(codeConfigUnreadable, t.line,
      'the match setting is neither a hash nor an array', t.text);
  return at + 1;
}

void _readMatchHash(_Builder b, List<_Token> inner) {
  var i = 0;
  while (i < inner.length) {
    if (inner[i].kind == _Kind.punct && inner[i].text == ',') {
      i++;
      continue;
    }
    if (i + 1 >= inner.length || inner[i + 1].kind != _Kind.arrow) {
      b.note(codeConfigUnreadable, inner[i].line,
          'this reader expected a field name and => inside the match hash',
          inner[i].text);
      return;
    }
    final field = inner[i].text;
    b.addSourceField(field);
    final at = i + 2;
    if (at >= inner.length) {
      b.note(codeConfigUnreadable, inner[i].line,
          'the match hash ends after $field', '');
      return;
    }
    if (inner[at].kind == _Kind.string) {
      b.addEntry(inner[at]);
      i = at + 1;
      continue;
    }
    if (inner[at].kind == _Kind.punct && inner[at].text == '[') {
      final list = _bracketed(inner, at, '[', ']');
      for (final e in list.body) {
        if (e.kind == _Kind.string) {
          b.addEntry(e);
        } else if (!(e.kind == _Kind.punct && e.text == ',')) {
          b.note(codeConfigUnreadable, e.line,
              'the match array holds something that is not a string', e.text);
        }
      }
      i = list.next;
      continue;
    }
    b.note(codeConfigUnreadable, inner[at].line,
        'the match value is neither a string nor an array', inner[at].text);
    return;
  }
}

void _readMatchFlatArray(_Builder b, List<_Token> inner) {
  var position = 0;
  for (final t in inner) {
    if (t.kind == _Kind.punct && t.text == ',') {
      continue;
    }
    if (t.kind != _Kind.string) {
      b.note(codeConfigUnreadable, t.line,
          'the match array holds something that is not a string', t.text);
      return;
    }
    if (position % 2 == 0) {
      b.addSourceField(t.text);
    } else {
      b.addEntry(t);
    }
    position++;
  }
  if (position % 2 != 0) {
    b.note(codeConfigUnreadable, inner.last.line,
        'the match array has an odd number of strings, so the last field has no pattern',
        '');
  }
}

int _readDefinitions(_Builder b, List<_Token> body, int at) {
  final t = body[at];
  if (!(t.kind == _Kind.punct && t.text == '{')) {
    b.note(codeConfigUnreadable, t.line, 'pattern_definitions is not a hash', t.text);
    return at + 1;
  }
  final inner = _bracketed(body, at, '{', '}');
  var i = 0;
  while (i < inner.body.length) {
    if (inner.body[i].kind == _Kind.punct && inner.body[i].text == ',') {
      i++;
      continue;
    }
    if (i + 2 >= inner.body.length ||
        inner.body[i + 1].kind != _Kind.arrow ||
        inner.body[i + 2].kind != _Kind.string) {
      b.note(codeConfigUnreadable, inner.body[i].line,
          'this reader expected a name, => and a definition inside pattern_definitions',
          inner.body[i].text);
      return inner.next;
    }
    final name = inner.body[i].text;
    if (!validPatternName(name)) {
      b.note(codeConfigUnreadable, inner.body[i].line,
          '"$name" is not a usable pattern name', '');
    } else {
      b.definitions[name] = inner.body[i + 2].text;
      b.definitionLines[name] = inner.body[i].line;
    }
    i += 3;
  }
  return inner.next;
}
