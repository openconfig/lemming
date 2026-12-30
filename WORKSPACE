load("@bazel_tools//tools/build_defs/repo:http.bzl", "http_archive")

# Hedron's Compile Commands Extractor for Bazel
# https://github.com/hedronvision/bazel-compile-commands-extractor
http_archive(
    name = "hedron_compile_commands",
    sha256 = "1b08abffbfbe89f6dbee6a5b33753792e8004f6a36f37c0f72115bec86e68724",
    strip_prefix = "bazel-compile-commands-extractor-abb61a688167623088f8768cc9264798df6a9d10",
    url = "https://github.com/hedronvision/bazel-compile-commands-extractor/archive/abb61a688167623088f8768cc9264798df6a9d10.tar.gz",
)

load("@hedron_compile_commands//:workspace_setup.bzl", "hedron_compile_commands_setup")

hedron_compile_commands_setup()

load("@hedron_compile_commands//:workspace_setup_transitive.bzl", "hedron_compile_commands_setup_transitive")

hedron_compile_commands_setup_transitive()

load("@hedron_compile_commands//:workspace_setup_transitive_transitive.bzl", "hedron_compile_commands_setup_transitive_transitive")

hedron_compile_commands_setup_transitive_transitive()

load("@hedron_compile_commands//:workspace_setup_transitive_transitive_transitive.bzl", "hedron_compile_commands_setup_transitive_transitive_transitive")

hedron_compile_commands_setup_transitive_transitive_transitive()

# External tools and libraries
http_archive(
    name = "com_github_grpc_grpc",
    strip_prefix = "grpc-1.70.0",
    urls = [
        "https://github.com/grpc/grpc/archive/refs/tags/v1.70.0.tar.gz",
    ],
)

http_archive(
    name = "com_google_protobuf",
    sha256 = "4717ac5e9b69bfed18b1cbc39b8fc87921e0518b68c4a84643d547720a7adbd5",
    strip_prefix = "protobuf-36.1",
    url = "https://github.com/protocolbuffers/protobuf/archive/refs/tags/v36.1.zip",
)

http_archive(
    name = "rules_cc",
    sha256 = "e1922c18da2a3b8514a45d9c086ed840468c93b8ff1449f25bb837006733729e",
    strip_prefix = "rules_cc-0.2.31",
    urls = ["https://github.com/bazelbuild/rules_cc/archive/refs/tags/0.2.31.tar.gz"],
)

http_archive(
    name = "rules_python",
    sha256 = "44e988b012873b47c710f53bfcd561e023f90417eb2991da61cf9205e2f16f6a",
    strip_prefix = "rules_python-2.5.2",
    url = "https://github.com/bazel-contrib/rules_python/releases/download/2.5.2/rules_python-2.5.2.tar.gz",
)

http_archive(
    name = "rules_pkg",
    sha256 = "b7215c636f22c1849f1c3142c72f4b954bb12bb8dcf3cbe229ae6e69cc6479db",
    urls = [
        "https://github.com/bazelbuild/rules_pkg/releases/download/1.4.0/rules_pkg-1.1.0.tar.gz",
    ],
)

http_archive(
    name = "com_google_absl",
    sha256 = "f9148fb00ec98a2396bdf875c99a78e6a70afa662b107862d92b285d857a8320",
    strip_prefix = "abseil-cpp-20250814.2",
    urls = [
        "https://github.com/abseil/abseil-cpp/releases/download/20250814.2/abseil-cpp-20250814.2.tar.gz",
    ],
)

http_archive(
    name = "build_bazel_rules_swift",
    sha256 = "d8bddcdfe6506ea2ef4326d8da93213c1f8c0cd1bc05d3479b99bb22da859786",
    url = "https://github.com/bazelbuild/rules_swift/releases/download/4.5.0/rules_swift.4.5.0.tar.gz",
)

http_archive(
    name = "rules_proto_grpc",
    sha256 = "a25b9992ded30441b0250b2a3e69638e94e664bffcbd77daac6dd355fc92dd17",
    strip_prefix = "rules_proto_grpc-5.8.0",
    urls = ["https://github.com/rules-proto-grpc/rules_proto_grpc/archive/5.8.0.tar.gz"],
)

http_archive(
    name = "io_bazel_rules_go",
    sha256 = "f27f6f8c2efc359ca23ee8c149180c75d6fefe6435236046c769fc387e8c8297",
    urls = [
        "https://mirror.bazel.build/github.com/bazel-contrib/rules_go/releases/download/v0.66.0/rules_go-v0.66.0.zip",
        "https://github.com/bazel-contrib/rules_go/releases/download/v0.66.0/rules_go-v0.66.0.zip",
    ],
)

http_archive(
    name = "bazel_gazelle",
    sha256 = "2f3768d1c257ee6802680397ffadd3d84bb7f0ee3a5944b9a810181ba76e52df",
    urls = [
        "https://mirror.bazel.build/github.com/bazelbuild/bazel-gazelle/releases/download/v0.55.0/bazel-gazelle-v0.55.0.tar.gz",
        "https://github.com/bazelbuild/bazel-gazelle/releases/download/v0.55.0/bazel-gazelle-v0.55.0.tar.gz",
    ],
)

http_archive(
    name = "rules_proto",
    sha256 = "14a225870ab4e91869652cfd69ef2028277fc1dc4910d65d353b62d6e0ae21f4",
    strip_prefix = "rules_proto-7.1.0",
    url = "https://github.com/bazelbuild/rules_proto/releases/download/7.1.0/rules_proto-7.1.0.tar.gz",
)

http_archive(
    name = "rules_oci",
    sha256 = "100b4fa90d9a7d341c3bf02c2354106c2a87ddaaaa8b91fef65c391877797a38",
    strip_prefix = "rules_oci-2.3.5",
    url = "https://github.com/bazel-contrib/rules_oci/releases/download/v2.3.5/rules_oci-v2.3.5.tar.gz",
)

http_archive(
    name = "bazel_skylib",
    sha256 = "37cdfbc6faefea94f7b37760a305c98c08981116c2bc9e821e3b423221fad8c8",
    urls = [
        "https://mirror.bazel.build/github.com/bazelbuild/bazel-skylib/releases/download/1.9.2/bazel-skylib-1.9.2.tar.gz",
        "https://github.com/bazelbuild/bazel-skylib/releases/download/1.9.2/bazel-skylib-1.9.2.tar.gz",
    ],
)

http_archive(
    name = "googleapis",
    sha256 = "2a0963d336b69d3aa6af72d6d0c2c092d2438cf61de922449870f449099ef312",
    strip_prefix = "googleapis-376e6be375320fe2b5c3539e2de10752406fff4b",
    urls = [
        "https://github.com/googleapis/googleapis/archive/376e6be375320fe2b5c3539e2de10752406fff4b.zip",
    ],
)

http_archive(
    name = "rules_distroless",
    sha256 = "42cc94bea06a871dffe857edab3fa6dfc57d491ffcc4eda08ea1b599ef631430",
    strip_prefix = "rules_distroless-0.11.2",
    url = "https://github.com/GoogleContainerTools/rules_distroless/releases/download/v0.11.2/rules_distroless-v0.11.2.tar.gz",
)

http_archive(
    name = "openconfig_gnmi",
    integrity = "sha256-gT+KUt+gbdG5osd1smxC02oFWV36b7CoXbrq1GtcQ6M=",
    strip_prefix = "gnmi-0.14.1",
    url = "https://github.com/openconfig/gnmi/archive/refs/tags/v0.14.1.tar.gz",
)

# The non-polyfill version of this is needed by rules_proto below.
http_archive(
    name = "bazel_features",
    sha256 = "2e2fdac7059d6f365253f1fdb8651f1fb3de5a55a3e5b8ad2a1208e8bf35673f",
    strip_prefix = "bazel_features-1.59.0",
    url = "https://github.com/bazel-contrib/bazel_features/releases/download/v1.59.0/bazel_features-v1.59.0.tar.gz",
)

load("@bazel_features//:deps.bzl", "bazel_features_deps")

bazel_features_deps()

load("@bazel_skylib//:workspace.bzl", "bazel_skylib_workspace")

bazel_skylib_workspace()

# Go

load("@bazel_gazelle//:deps.bzl", "gazelle_dependencies")
load("@io_bazel_rules_go//go:deps.bzl", "go_register_toolchains", "go_rules_dependencies")

go_rules_dependencies()

go_register_toolchains(version = "1.25.0")

# Create the host platform repository transitively required by rules_go.
load("@bazel_tools//tools/build_defs/repo:utils.bzl", "maybe")
load("@platforms//host:extension.bzl", "host_platform_repo")

maybe(
    host_platform_repo,
    name = "host_platform",
)

# go_repositories

load("//:repositories.bzl", "go_dependencies", "go_repositories")

# gazelle:repository_macro repositories.bzl%go_dependencies
go_dependencies()

# gazelle:repository_macro repositories.bzl%go_repositories
go_repositories()

gazelle_dependencies()

# Protobuf and gRPC

load("@com_github_grpc_grpc//bazel:grpc_deps.bzl", "grpc_deps")

grpc_deps()

load("@rules_proto_grpc//:repositories.bzl", "rules_proto_grpc_repos", "rules_proto_grpc_toolchains")

rules_proto_grpc_toolchains()

rules_proto_grpc_repos()

load("@rules_proto//proto:repositories.bzl", "rules_proto_dependencies")

rules_proto_dependencies()

load("@rules_proto//proto:toolchains.bzl", "rules_proto_toolchains")

rules_proto_toolchains()

load("@com_google_protobuf//:protobuf_deps.bzl", "protobuf_deps")

protobuf_deps()

#load("@com_google_googleapis//:repository_rules.bzl", "switched_rules_by_language")
load("@googleapis//:repository_rules.bzl", "switched_rules_by_language")

switched_rules_by_language(
    name = "com_google_googleapis_imports",
    cc = True,
    grpc = True,
)

# Distroless

load("@rules_distroless//distroless:dependencies.bzl", "distroless_dependencies")

distroless_dependencies()

load("@rules_distroless//distroless:toolchains.bzl", "distroless_register_toolchains")

distroless_register_toolchains()

load("@rules_distroless//apt:index.bzl", "deb_index")

# bazel run @bookworm//:lock
deb_index(
    name = "bookworm",
    lock = "//:bookworm.lock.json",
    manifest = "//:bookworm.yaml",
)

load("@bookworm//:packages.bzl", "bookworm_packages")

bookworm_packages()

# OCI Container

load("@rules_oci//oci:dependencies.bzl", "rules_oci_dependencies")

rules_oci_dependencies()

load("@rules_oci//oci:repositories.bzl", "oci_register_toolchains")

# Crane was removed in rules_oci v2.x so digests from v1.x won't match v2.x.
oci_register_toolchains(name = "oci")

load("@rules_python//python:repositories.bzl", "py_repositories")

py_repositories()

load("@rules_pkg//:deps.bzl", "rules_pkg_dependencies")

rules_pkg_dependencies()

load(
    "@build_bazel_rules_swift//swift:repositories.bzl",
    "swift_rules_dependencies",
)

swift_rules_dependencies()

# External non-Go or bazel friendly dependencies

http_archive(
    name = "com_github_opencomputeproject_sai",
    build_file_content = """
load("@rules_cc//cc:defs.bzl", "cc_library")

cc_library(
    name = "sai",
    hdrs = glob(["inc/*.h","experimental/*.h"]),
    includes = ["inc", "experimental"],
    visibility = ["//visibility:public"],
)
""",
    patch_args = ["-p1"],
    patches = ["//patches:sai.patch"],
    sha256 = "8c6551c36f95fd0e6bc290b94be1f18ff048d24d3aaf996946ba8b3dde44904b",
    strip_prefix = "SAI-1.19.2",
    urls = ["https://github.com/opencomputeproject/SAI/archive/refs/tags/v1.19.2.tar.gz"],
)

http_archive(
    name = "com_github_gflags_gflags",
    sha256 = "1b5e0648d7b94021895086e65479b4eaca7935eecfffd7dd9512eb576181c53d",
    strip_prefix = "gflags-2.3.1",
    urls = ["https://github.com/gflags/gflags/archive/v2.3.1.tar.gz"],
)

http_archive(
    name = "com_github_google_glog",
    sha256 = "c17d85c03ad9630006ef32c7be7c65656aba2e7e2fbfc82226b7e680c771fc88",
    strip_prefix = "glog-0.7.1",
    urls = ["https://github.com/google/glog/archive/v0.7.1.zip"],
)

load("@rules_oci//oci:pull.bzl", "oci_pull")

oci_pull(
    name = "debian_bookworm",
    digest = "sha256:db311a288aef4e4e0a3c2c1de9a948150774c7a16ac449fc117c899faff8902c",  # bookworm as of 06/20/24
    image = "debian",
    platforms = ["linux/amd64"],
)

oci_pull(
    name = "distroless_static_debug_nonroot",
    digest = "sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a",  # debug-nonroot as of 06/20/24
    image = "gcr.io/distroless/static",
    platforms = ["linux/amd64"],
)
