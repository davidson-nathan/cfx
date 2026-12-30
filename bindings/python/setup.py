"""Build a platform wheel from the monorepo's C library for ctypes."""
import os
import platform
import re
import subprocess
import sys
from pathlib import Path

from setuptools import setup
from setuptools.command.bdist_wheel import bdist_wheel
from setuptools.command.build_py import build_py

ROOT = Path(__file__).resolve().parents[2]


def release_version():
    tag = os.environ.get("CFX_VERSION_TAG")
    if not tag:
        try:
            tag = subprocess.check_output(
                ["git", "describe", "--tags", "--exact-match", "--match", "v[0-9]*"],
                cwd=ROOT, text=True, stderr=subprocess.DEVNULL
            ).strip()
        except (OSError, subprocess.CalledProcessError):
            return "0.0.0.dev0"
    return tag[1:] if re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?", tag) else "0.0.0.dev0"


class NativeBuild(build_py):
    def run(self):
        super().run()
        build = Path(self.get_finalized_command("build").build_temp).resolve()
        package = Path(self.build_lib).resolve() / "cfx"
        version = self.distribution.get_version()
        subprocess.run(["cmake", "-S", str(ROOT / "c"), "-B", str(build),
                        "-DBUILD_SHARED_LIBS=ON", "-DBUILD_TESTING=OFF",
                        "-DCMAKE_BUILD_TYPE=Release"], check=True)
        subprocess.run(["cmake", "--build", str(build), "--config", "Release"], check=True)
        libraries = [f for f in build.rglob("*") if f.name in
                     {"libcfx.so", "libcfx.dylib", "cfx.dll", "libcfx.dll"}]
        if len(libraries) != 1:
            raise RuntimeError(f"Expected one CFX library, found {libraries}")
        if sys.platform == "darwin":
            arch = platform.machine()
            actual = subprocess.check_output(["lipo", "-archs", str(libraries[0])], text=True).strip()
            if actual != arch or arch not in ("arm64", "x86_64"):
                raise RuntimeError(f"Expected native {arch} library, got {actual}")
        target = package / "_native"
        target.mkdir(exist_ok=True)
        self.copy_file(str(libraries[0]), str(target))
        (package / "_version_generated.py").write_text(f"VERSION = {version!r}\n")


class NativeWheel(bdist_wheel):
    def finalize_options(self):
        super().finalize_options()
        self.root_is_pure = False

    def get_tag(self):
        tag = super().get_tag()[2]
        if sys.platform == "darwin":
            # Python may be universal2, but CMake builds a single native library.
            arch = platform.machine()
            tag = re.sub(r"_(universal2|arm64|x86_64)$", "_" + arch, tag)
        return "py3", "none", tag


metadata = ROOT / "build/python/metadata"
metadata.mkdir(parents=True, exist_ok=True)
setup(options={"build": {"build_base": str(ROOT / "build/python")},
               "egg_info": {"egg_base": str(metadata)}},
      version=release_version(), cmdclass={"build_py": NativeBuild, "bdist_wheel": NativeWheel})
