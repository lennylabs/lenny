#!/bin/sh
# SPDX-License-Identifier: MIT
# Run the restore catch-up model with TLC, on the host's Java by default or
# inside a container that has no network and sees only the model and the
# TLC jar.
#
# Usage: tests/formal/restorecatchup/run.sh <path-to-tla2tools.jar> <output-dir> <scenario> <variant> [property ...]
#
# <scenario> names a configuration file <scenario>.cfg in this directory.
# <variant> is Design (the design as written, no fix), Fixed (every fix),
# or fix names joined by +, such as skip+boot; the fixes are skip, boot,
# late, serve, and hid (README.md, "Fixes"). With no property named, TLC checks
# the invariants and properties the configuration lists; with properties
# named, it checks only those. TLC also reports a deadlock unless
# TLC_NODEADLOCK=1.
#
# The runner first checks the jar's SHA-256 against the pinned release and
# stops when it differs. The model is plain TLA+, so no PlusCal translation
# is checked. It writes <scenario>-<variant>.cfg, <scenario>-<variant>.log,
# and <scenario>-<variant>.receipt to the output directory. The log ends
# with TLC's verdict: "No error has been found", or the violated invariant
# or property, or the deadlock, with the behavior that reaches it.
#
# TLC_WORKERS sets the TLC worker count (default 8), TLC_HEAP the JVM heap
# (default 12g), and TLC_MAX_SECONDS the wall time after which the runner
# stops TLC (default 3600); a stopped run's log has no verdict, and the
# receipt records it as not finished. The runner uses TLC_JAVA, else
# $JAVA_HOME/bin/java, else java on the PATH, and stops when that runtime
# does not start; TLC 1.7.4 needs Java 11 or later. TLC_DOCKER=1 runs TLC
# in the eclipse-temurin:21-jdk container instead, with no network. With
# TLC_DOCKER=1, TLC_DETACH=1 starts the container detached under the name
# tlc-<scenario>-<variant> and returns; read the log when it stops. TLC_TAG
# appends -<tag> to the names of the output files.
set -eu

# TLC v1.7.4, https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar
pinned_sha256=936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88

jar=${1:?path to tla2tools.jar}
out=${2:?output directory}
scenario=${3:?scenario}
variant=${4:?variant: Design, Fixed, or fixes joined by +}
shift 4

case $variant in
  Design) fixes='{}' ;;
  Fixed) fixes='{"skip", "boot", "late", "serve", "hid"}' ;;
  *)
    fixes=""
    for f in $(printf '%s' "$variant" | tr '+' ' '); do
      case $f in
        skip|boot|late|serve|hid) ;;
        *) echo "run.sh: unknown fix $f in variant $variant" >&2; exit 2 ;;
      esac
      fixes="${fixes:+$fixes, }\"$f\""
    done
    fixes="{$fixes}"
    ;;
esac

max_seconds=${TLC_MAX_SECONDS:-3600}
case $max_seconds in
  '' | *[!0-9]*)
    echo "run.sh: TLC_MAX_SECONDS is '$max_seconds', not a whole number of seconds" >&2
    exit 2
    ;;
esac

here=$(cd "$(dirname "$0")" && pwd)
base="$here/$scenario.cfg"
if [ ! -f "$base" ]; then
  echo "run.sh: no configuration $base" >&2
  exit 2
fi
mkdir -p "$out"
out=$(cd "$out" && pwd)
jar_dir=$(cd "$(dirname "$jar")" && pwd)
jar_name=$(basename "$jar")

if command -v sha256sum >/dev/null 2>&1; then
  sum=$(sha256sum "$jar_dir/$jar_name" | cut -d' ' -f1)
else
  sum=$(shasum -a 256 "$jar_dir/$jar_name" | cut -d' ' -f1)
fi
if [ "$sum" != "$pinned_sha256" ]; then
  echo "run.sh: $jar has SHA-256 $sum, not the pinned $pinned_sha256" >&2
  exit 1
fi

if [ "${TLC_DOCKER:-0}" != 1 ]; then
  java=${TLC_JAVA:-${JAVA_HOME:+$JAVA_HOME/bin/java}}
  java=${java:-java}
  if ! "$java" -version >/dev/null 2>&1; then
    echo "run.sh: no Java runtime starts at $java; set TLC_JAVA or JAVA_HOME, or run with TLC_DOCKER=1" >&2
    exit 1
  fi
fi

# TLC writes its state under a work directory that `mktemp -d` makes. The
# runner refuses to start when the volume holding that directory has less
# free space than TLC_MIN_FREE_GB gibibytes (default 100). It measures the
# directory a probe `mktemp -d` makes, because the platforms differ in
# where mktemp puts it.
if [ "${TLC_DOCKER:-0}" != 1 ]; then
  min_free_gb=${TLC_MIN_FREE_GB:-100}
  case $min_free_gb in
    '' | *[!0-9]*)
      echo "run.sh: TLC_MIN_FREE_GB is '$min_free_gb', not a whole number of gibibytes" >&2
      exit 2
      ;;
  esac
  probe=$(mktemp -d)
  tmp_dir=$(dirname "$probe")
  free_kb=$(df -Pk "$probe" | awk 'NR == 2 { print $4 }')
  rmdir "$probe"
  case $free_kb in
    '' | *[!0-9]*)
      echo "run.sh: df reports no free space for $tmp_dir" >&2
      exit 1
      ;;
  esac
  if [ "$free_kb" -lt $((min_free_gb * 1048576)) ]; then
    echo "run.sh: the volume holding $tmp_dir has $((free_kb / 1048576)) GiB free, under the threshold of $min_free_gb GiB (TLC_MIN_FREE_GB); free space before running TLC" >&2
    exit 1
  fi
fi

name="$scenario-$variant${TLC_TAG:+-$TLC_TAG}"
cfg="$out/$name.cfg"

# The effective configuration: the scenario's constants, the fixes, and
# either the listed checks or the ones named on the command line.
{
  if [ $# -eq 0 ]; then
    cat "$base"
  else
    sed '/^INVARIANTS/,$d' "$base"
    for p in "$@"; do
      case $p in
        CatchupFinishes|EntriesEventuallyApplied) echo "PROPERTY $p" ;;
        *) echo "INVARIANT $p" ;;
      esac
    done
  fi
  echo "CONSTANT Fixes = $fixes"
} > "$cfg"

{
  echo "tlc_release=v1.7.4"
  echo "jar_sha256=$sum"
  echo "scenario=$scenario"
  echo "variant=$variant"
  echo "fixes=$fixes"
  echo "checks=${*:-all listed in $scenario.cfg}"
  echo "workers=${TLC_WORKERS:-8}"
  echo "heap=${TLC_HEAP:-12g}"
  echo "max_seconds=$max_seconds"
  echo "started=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
} > "$out/$name.receipt"

deadlock=""
if [ "${TLC_NODEADLOCK:-0}" = 1 ]; then
  deadlock="-deadlock"
fi

# perl's alarm stops TLC at the wall-time limit: exec keeps the process,
# and SIGALRM ends the JVM.
script="set -eu
mkdir -p /tmp/run
cp /model/RestoreCatchup.tla /tmp/run/
cp /out/$name.cfg /tmp/run/$name.cfg
cd /tmp/run
rc=0
perl -e 'alarm shift; exec @ARGV' $max_seconds \\
  java -XX:+UseParallelGC -Xmx${TLC_HEAP:-12g} -cp /tla/tla2tools.jar tlc2.TLC \\
  -workers ${TLC_WORKERS:-8} -cleanup $deadlock \\
  -metadir /tmp/run/states -config $name.cfg RestoreCatchup.tla \\
  > /out/$name.log 2>&1 || rc=\$?
if [ \$rc -eq 142 ]; then
  echo 'finished=no, stopped at the wall-time limit' >> /out/$name.receipt
  echo 'run.sh: TLC stopped at the wall-time limit; the run did not finish' >> /out/$name.log
else
  echo \"finished=yes, exit \$rc, \$(date -u +%Y-%m-%dT%H:%M:%SZ)\" >> /out/$name.receipt
fi
tail -n 3 /out/$name.log"

if [ "${TLC_DOCKER:-0}" != 1 ]; then
  echo "java=$("$java" -version 2>&1 | head -n 1)" >> "$out/$name.receipt"
  work=$(mktemp -d)
  # Remove the work directory and TLC's state in it however the run
  # ends. INT and TERM exit, which runs the EXIT trap.
  trap 'rm -rf "$work"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  host_script=$(printf '%s\n' "$script" | sed \
    -e "s#/tmp/run#$work/run#g" \
    -e "s#/model/#$here/#g" -e "s#/out/#$out/#g" \
    -e "s#/tla/tla2tools.jar#$jar_dir/$jar_name#g" -e "s#^  java #  \"$java\" #")
  rc=0
  sh -c "$host_script" || rc=$?
  rm -rf "$work"
  exit $rc
fi

if [ "${TLC_DETACH:-0}" = 1 ]; then
  exec docker run -d --name "tlc-$name" --network none \
    -v "$jar_dir/$jar_name:/tla/tla2tools.jar:ro" \
    -v "$here:/model:ro" \
    -v "$out:/out" \
    eclipse-temurin:21-jdk sh -c "$script"
fi

exec docker run --rm --network none \
  -v "$jar_dir/$jar_name:/tla/tla2tools.jar:ro" \
  -v "$here:/model:ro" \
  -v "$out:/out" \
  eclipse-temurin:21-jdk sh -c "$script"
