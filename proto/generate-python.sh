#!/bin/sh
# Writes the Python code of the worker contract (spec 035, ADR-0127).
# usage: sh proto/generate-python.sh [output folder]
set -eu

out="${1:-workers/python/aion_worker/gen}"
python="bin/pyvenv/bin/python"
if [ ! -x "$python" ]; then
  echo "bin/pyvenv is missing: run make generate, which installs grpcio-tools there" >&2
  exit 1
fi

rm -rf "$out"
mkdir -p "$out"
"$python" -m grpc_tools.protoc -I proto \
  --python_out="$out" --pyi_out="$out" --grpc_python_out="$out" \
  proto/aion/worker/v1/worker.proto

# The generated files import "aion.worker.v1"; inside the package of the worker the path is longer.
for file in "$out"/aion/worker/v1/*.py "$out"/aion/worker/v1/*.pyi; do
  sed -i 's/^from aion\.worker\.v1 import /from aion_worker.gen.aion.worker.v1 import /; s/^import aion\.worker\.v1\./import aion_worker.gen.aion.worker.v1./' "$file"
done
for folder in "$out" "$out/aion" "$out/aion/worker" "$out/aion/worker/v1"; do
  : > "$folder/__init__.py"
done
