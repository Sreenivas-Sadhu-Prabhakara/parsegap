/// Turning a grok expression into the regular expression an engine could
/// compile, and saying what it declares and what it could not resolve.
///
/// This is a port of backend/domain/expand.go, kept small and pure on purpose:
/// it is the one piece of the product the browser can do for itself, and
/// test/domain/parity_test.dart holds it to the Go one input by input, against
/// a fixture the Go side regenerates and checks.
///
/// Nothing here compiles anything. Expansion is string work over the corpus;
/// only an engine can say whether the result compiles, and the browser has no
/// engine that agrees with the product's.
library;

import 'models.dart';

/// The type suffixes Logstash's grok filter understands. A suffix that is not
/// one of these is read as part of the field name rather than discarded, so
/// nothing the pattern set wrote is thrown away silently.
const Set<String> knownConverters = <String>{
  'int',
  'long',
  'float',
  'double',
  'boolean',
};

/// How deep a chain of names may go before the expansion gives up.
const int maxExpansionDepth = 60;

/// The longest single expression this app will expand. A round number.
const int maxExpressionChars = 20000;

/// One capture a grok expression declares.
class DeclaredField {
  const DeclaredField({
    required this.name,
    required this.group,
    required this.converter,
    required this.ordinal,
  });

  /// The field as the pattern set writes it, with ECS bracket paths flattened:
  /// `[source][ip]` is reported as `source.ip`.
  final String name;

  /// The synthetic, sequential name this app gave the capture group. It is not
  /// derived from [name] because two different field names can sanitise to the
  /// same identifier, and a shared group would attribute one field's value to
  /// the other.
  final String group;

  /// The `:int`, `:float`, `:long`, `:double` or `:boolean` suffix, kept
  /// because the pattern set said it. This app never applies it.
  final String converter;

  final int ordinal;
}

/// What [expand] made of one expression.
class Expansion {
  Expansion({
    required this.source,
    required this.fields,
    required this.unknownNames,
    required this.retiredNames,
    required this.recursiveNames,
    required this.usedNames,
  });

  final String source;
  final List<DeclaredField> fields;
  final List<String> unknownNames;
  final List<String> retiredNames;
  final List<String> recursiveNames;
  final List<String> usedNames;

  /// Whether the expansion produced a regular expression worth handing to an
  /// engine. It says nothing about whether that expression compiles.
  bool get resolved =>
      unknownNames.isEmpty && retiredNames.isEmpty && recursiveNames.isEmpty;
}

/// The corpus as the expander uses it: patterns by name, for one library.
class PatternLibrary {
  PatternLibrary(this.name, Iterable<GrokPattern> patterns)
      : _byName = <String, GrokPattern>{
          for (final p in patterns)
            if (p.library == name) p.name: p,
        };

  final String name;
  final Map<String, GrokPattern> _byName;

  int get length => _byName.length;

  int get activeCount => _byName.values.where((p) => p.active).length;

  GrokPattern? lookup(String name) => _byName[name];

  List<String> get names => _byName.keys.toList()..sort();

  /// A copy with extra definitions layered over it, as a grok filter's
  /// `pattern_definitions` setting does. They are the user's own and are never
  /// written to the corpus.
  PatternLibrary withInlineDefinitions(Map<String, String> defs) {
    if (defs.isEmpty) {
      return this;
    }
    final libraryName = name;
    final merged = <GrokPattern>[..._byName.values];
    defs.forEach((patternName, definition) {
      merged.add(GrokPattern(
        library: libraryName,
        name: patternName,
        definition: definition,
        citation: 'defined inline by the pattern set',
        active: true,
        source: Source.user,
      ));
    });
    return PatternLibrary(libraryName, merged);
  }
}

/// Resolves every `%{NAME}` in [expr] against [lib].
Expansion expand(String expr, PatternLibrary lib) {
  final e = _Expander(lib);
  final b = StringBuffer();
  e.expandInto(b, expr, <String>{}, 0);
  return Expansion(
    source: b.toString(),
    fields: e.fields,
    unknownNames: e.unknown,
    retiredNames: e.retired,
    recursiveNames: e.recursive,
    usedNames: e.used.toList()..sort(),
  );
}

class _Expander {
  _Expander(this.lib);

  final PatternLibrary lib;
  final List<DeclaredField> fields = <DeclaredField>[];
  final List<String> unknown = <String>[];
  final List<String> retired = <String>[];
  final List<String> recursive = <String>[];
  final Set<String> used = <String>{};

  void _note(List<String> list, String name) {
    if (!list.contains(name)) {
      list.add(name);
    }
  }

  String _nextGroup(String name, String converter) {
    final g = 'g${fields.length}';
    fields.add(DeclaredField(
      name: name,
      group: g,
      converter: converter,
      ordinal: fields.length,
    ));
    return g;
  }

  void expandInto(StringBuffer b, String def, Set<String> stack, int depth) {
    if (depth > maxExpansionDepth) {
      b.write(def);
      return;
    }
    var i = 0;
    while (i < def.length) {
      // An escaped character is copied out whole, so that a \% or a \( is never
      // read as the start of anything.
      if (def[i] == r'\' && i + 1 < def.length) {
        b.write(def.substring(i, i + 2));
        i += 2;
        continue;
      }
      if (def.startsWith('%{', i)) {
        final end = def.indexOf('}', i + 2);
        if (end >= 0) {
          final inner = def.substring(i + 2, end);
          final ref = _splitReference(inner);
          if (ref != null) {
            _writeReference(b, ref, stack, depth);
            i = end + 1;
            continue;
          }
        }
        b.write('%{');
        i += 2;
        continue;
      }
      final group = _namedGroupAt(def, i);
      if (group != null) {
        b.write('(?<');
        b.write(_nextGroup(flattenFieldName(group.name), ''));
        b.write('>');
        i += group.width;
        continue;
      }
      b.write(def[i]);
      i++;
    }
  }

  void _writeReference(
      StringBuffer b, _Reference ref, Set<String> stack, int depth) {
    final pattern = lib.lookup(ref.name);
    if (pattern == null) {
      _note(unknown, ref.name);
      // Nothing can stand in for a definition that is not there, so the
      // reference is written back as it was. The expression will not be run: an
      // unresolved name is a finding of its own, never a silent gap.
      b.write('%{${ref.name}}');
      return;
    }
    if (!pattern.active) {
      _note(retired, ref.name);
      b.write('%{${ref.name}}');
      return;
    }
    if (stack.contains(ref.name)) {
      _note(recursive, ref.name);
      b.write('%{${ref.name}}');
      return;
    }
    used.add(ref.name);

    if (ref.field.isNotEmpty) {
      b.write('(?<');
      b.write(_nextGroup(flattenFieldName(ref.field), ref.converter));
      b.write('>');
    } else {
      b.write('(?:');
    }
    stack.add(ref.name);
    expandInto(b, pattern.definition, stack, depth + 1);
    stack.remove(ref.name);
    b.write(')');
  }
}

class _Reference {
  const _Reference(this.name, this.field, this.converter);

  final String name;
  final String field;
  final String converter;
}

/// Reads the inside of a `%{ }`.
///
/// The accepted forms are NAME, NAME:field and NAME:field:converter. A third
/// part that is not one of Logstash's converters is read as part of the field
/// name, because dropping it would change which field the report is about.
_Reference? _splitReference(String inner) {
  final parts = inner.split(':');
  final name = parts[0];
  if (!validPatternName(name)) {
    return null;
  }
  if (parts.length == 1) {
    return _Reference(name, '', '');
  }
  var field = parts[1];
  var converter = '';
  if (parts.length >= 3) {
    // Everything after the second colon is one piece again, so that a field
    // name carrying a colon survives.
    final rest = parts.sublist(2).join(':');
    if (parts.length == 3 && knownConverters.contains(rest)) {
      converter = rest;
    } else {
      field = '${parts[1]}:$rest';
    }
  }
  if (field.trim().isEmpty) {
    return _Reference(name, '', '');
  }
  return _Reference(name, field, converter);
}

class _NamedGroup {
  const _NamedGroup(this.name, this.width);

  final String name;
  final int width;
}

/// Whether a named capture group starts at [i], and how wide its opening is.
///
/// `(?<name>` is a group; `(?<=` and `(?<!` are lookbehind and are not.
/// `(?P<name>` is the same group written the other way. Nothing else beginning
/// with `(?` is touched, so an atomic group `(?>` and a non-capturing group
/// `(?:` pass through exactly as written.
_NamedGroup? _namedGroupAt(String def, int i) {
  int open;
  if (def.startsWith('(?P<', i)) {
    open = 4;
  } else if (def.startsWith('(?<', i)) {
    open = 3;
  } else {
    return null;
  }
  if (i + open >= def.length) {
    return null;
  }
  final c = def[i + open];
  if (c == '=' || c == '!') {
    return null;
  }
  final end = def.indexOf('>', i + open);
  if (end < 0) {
    return null;
  }
  return _NamedGroup(def.substring(i + open, end), end - i + 1);
}

/// Turns an ECS bracket path into the dotted form the rest of this app writes:
/// `[source][ip]` becomes `source.ip`. A name with no brackets is unchanged.
String flattenFieldName(String name) {
  if (!name.contains('[')) {
    return name;
  }
  final parts = <String>[];
  final cur = StringBuffer();
  for (final r in name.split('')) {
    if (r == '[' || r == ']') {
      if (cur.isNotEmpty) {
        parts.add(cur.toString());
        cur.clear();
      }
    } else {
      cur.write(r);
    }
  }
  if (cur.isNotEmpty) {
    parts.add(cur.toString());
  }
  if (parts.isEmpty) {
    return name;
  }
  return parts.join('.');
}

/// Every field name a single expression declares more than once, sorted.
///
/// It is reported because engines disagree about it: the product's engine
/// accepts the duplicate and keeps every capture, others refuse the expression
/// outright. A pattern set that relies on either behaviour is relying on
/// something the pattern itself does not settle.
List<String> duplicateFieldNames(List<DeclaredField> fields) {
  final counts = <String, int>{};
  for (final f in fields) {
    counts[f.name] = (counts[f.name] ?? 0) + 1;
  }
  final out = counts.entries
      .where((e) => e.value > 1)
      .map((e) => e.key)
      .toList()
    ..sort();
  return out;
}

/// Whether [s] is a name a grok reference may carry.
bool validPatternName(String s) {
  if (s.isEmpty || s.length > 64) {
    return false;
  }
  for (final code in s.codeUnits) {
    final isLower = code >= 0x61 && code <= 0x7a;
    final isUpper = code >= 0x41 && code <= 0x5a;
    final isDigit = code >= 0x30 && code <= 0x39;
    final isOther = code == 0x5f || code == 0x2d || code == 0x40; // _ - @
    if (!isLower && !isUpper && !isDigit && !isOther) {
      return false;
    }
  }
  return true;
}
