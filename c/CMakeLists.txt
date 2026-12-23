cmake_minimum_required(VERSION 3.16)
project(cfx LANGUAGES C)

include(${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXGitVersion.cmake)
include(${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXPkgConfig.cmake)

function(cfx_enable_test_assertions target)
  if(MSVC)
    target_compile_options(${target} PRIVATE /UNDEBUG)
  else()
    target_compile_options(${target} PRIVATE -UNDEBUG)
  endif()
endfunction()

include(GNUInstallDirs)
include(CMakePackageConfigHelpers)

set(CMAKE_C_STANDARD 17)
set(CMAKE_C_STANDARD_REQUIRED ON)
set(CMAKE_C_EXTENSIONS OFF)
option(CFX_ENABLE_SANITIZERS "Enable AddressSanitizer and UndefinedBehaviorSanitizer" OFF)
option(CFX_BUILD_BENCHMARKS "Build the C benchmark harness" OFF)

add_library(cfx src/cfx.c)
add_library(cfx::c ALIAS cfx)
set_target_properties(cfx PROPERTIES
  EXPORT_NAME c
  WINDOWS_EXPORT_ALL_SYMBOLS ON
  POSITION_INDEPENDENT_CODE ON
)
target_include_directories(cfx PUBLIC
  $<BUILD_INTERFACE:${CMAKE_CURRENT_SOURCE_DIR}/../abi>
  $<INSTALL_INTERFACE:${CMAKE_INSTALL_INCLUDEDIR}>
)
target_compile_definitions(cfx PUBLIC CFX_USE_GENERATED_VERSION=1)
if(MSVC)
  target_compile_options(cfx PRIVATE /W4)
else()
  target_compile_options(cfx PRIVATE -Wall -Wextra -Wpedantic -Wconversion -Wshadow)
endif()
if(UNIX)
  target_link_libraries(cfx PRIVATE m)
endif()
if(CFX_ENABLE_SANITIZERS)
  target_compile_options(cfx PUBLIC -fsanitize=address,undefined -fno-omit-frame-pointer)
  target_link_options(cfx PUBLIC -fsanitize=address,undefined)
endif()
install(TARGETS cfx EXPORT CFXCTargets
  ARCHIVE DESTINATION ${CMAKE_INSTALL_LIBDIR}
  LIBRARY DESTINATION ${CMAKE_INSTALL_LIBDIR}
  RUNTIME DESTINATION ${CMAKE_INSTALL_BINDIR}
  INCLUDES DESTINATION ${CMAKE_INSTALL_INCLUDEDIR}
)
install(FILES
  ${CMAKE_CURRENT_SOURCE_DIR}/../abi/cfx.h
  ${CMAKE_CURRENT_SOURCE_DIR}/../abi/cfx_version.h
  ${CMAKE_CURRENT_SOURCE_DIR}/../abi/cfx_version_generated.h
  DESTINATION ${CMAKE_INSTALL_INCLUDEDIR}
)
install(EXPORT CFXCTargets
  FILE CFXCTargets.cmake
  NAMESPACE cfx::
  DESTINATION ${CMAKE_INSTALL_LIBDIR}/cmake/CFXC
)
configure_package_config_file(cmake/CFXCConfig.cmake.in
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCConfig.cmake
  INSTALL_DESTINATION ${CMAKE_INSTALL_LIBDIR}/cmake/CFXC
)
configure_file(
  ${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXPackageVersion.cmake.in
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCConfigVersion.cmake
  @ONLY
)
install(FILES
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCConfig.cmake
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCConfigVersion.cmake
  DESTINATION ${CMAKE_INSTALL_LIBDIR}/cmake/CFXC
)
set(_cfx_pkg_libs "-lcfx")
if(UNIX)
  string(APPEND _cfx_pkg_libs " -lm")
endif()
cfx_install_pkg_config(
  "${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXPkgConfig.pc.in"
  cfx "CFX C configuration library" "${_cfx_pkg_libs}" "" ""
)

include(CTest)
if(BUILD_TESTING)
  add_executable(cfx_c_example examples/main.c)
  target_link_libraries(cfx_c_example PRIVATE cfx::c)
  target_compile_definitions(cfx_c_example PRIVATE "CFX_EXPECT_VERSION=\"${CFX_VERSION}\"")
  add_test(NAME cfx_c_example_output COMMAND ${CMAKE_COMMAND}
    "-DEXAMPLE=$<TARGET_FILE:cfx_c_example>"
    "-DFIXTURE=${CMAKE_CURRENT_SOURCE_DIR}/../tests/fixtures/examples/c/basic.stdout"
    -P "${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXCheckExampleOutput.cmake")

  set(cfx_spec_manifest "${CMAKE_CURRENT_BINARY_DIR}/spec-fixtures.txt")
  file(WRITE "${cfx_spec_manifest}" "")
  foreach(language IN ITEMS conf ini cfx)
    if(language STREQUAL "conf")
      set(extension conf)
    elseif(language STREQUAL "ini")
      set(extension ini)
    else()
      set(extension cfx)
    endif()
    foreach(category IN ITEMS valid invalid canonical lossless limits)
      set(fixture_dir "${CMAKE_CURRENT_SOURCE_DIR}/../tests/fixtures/spec/${language}/${category}")
      if(NOT IS_DIRECTORY "${fixture_dir}")
        message(FATAL_ERROR "Missing specification fixture directory: ${fixture_dir}")
      endif()
      file(GLOB fixture_sources CONFIGURE_DEPENDS LIST_DIRECTORIES false
        "${fixture_dir}/*.${extension}")
      if(NOT fixture_sources)
        message(FATAL_ERROR "No ${extension} specification fixtures in ${fixture_dir}")
      endif()
      foreach(fixture IN LISTS fixture_sources)
        get_filename_component(stem "${fixture}" NAME_WE)
        file(APPEND "${cfx_spec_manifest}" "${language}\t${category}\t${stem}\n")
      endforeach()
    endforeach()
  endforeach()

  add_executable(cfx_abi_misuse_test ../abi/tests/abi_misuse_test.c)
  target_link_libraries(cfx_abi_misuse_test PRIVATE cfx)
  target_include_directories(cfx_abi_misuse_test PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  add_test(NAME cfx_abi_misuse COMMAND cfx_abi_misuse_test)

  add_executable(cfx_api_test tests/api_test.c)
  target_link_libraries(cfx_api_test PRIVATE cfx)
  target_include_directories(cfx_api_test PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  target_compile_definitions(cfx_api_test PRIVATE "CFX_EXPECT_VERSION=\"${CFX_VERSION}\"")
  add_test(NAME cfx_api COMMAND cfx_api_test)

  # cfx_file_test writes its own fixtures at run time. file(WRITE) would
  # translate line endings to CRLF on Windows, and the test depends on exact
  # byte counts and intentional CRLF bytes.
  set(cfx_file_test_dir "${CMAKE_CURRENT_BINARY_DIR}/file-tests")
  file(MAKE_DIRECTORY "${cfx_file_test_dir}")
  add_executable(cfx_file_test tests/file_test.c)
  target_link_libraries(cfx_file_test PRIVATE cfx)
  add_test(NAME cfx_file COMMAND cfx_file_test)
  set_tests_properties(cfx_file PROPERTIES WORKING_DIRECTORY "${cfx_file_test_dir}")

  add_executable(cfx_numeric_test tests/numeric_test.c)
  target_link_libraries(cfx_numeric_test PRIVATE cfx)
  if(UNIX)
    target_link_libraries(cfx_numeric_test PRIVATE m)
  endif()
  add_test(NAME cfx_numeric COMMAND cfx_numeric_test)
  add_test(NAME cfx_numeric_locale COMMAND cfx_numeric_test --comma-locale)
  set_tests_properties(cfx_numeric_locale PROPERTIES SKIP_RETURN_CODE 77)

  add_executable(cfx_alloc_failure_test tests/alloc_failure_test.c)
  target_link_libraries(cfx_alloc_failure_test PRIVATE cfx)
  target_include_directories(cfx_alloc_failure_test PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  add_test(NAME cfx_alloc_failure COMMAND cfx_alloc_failure_test)

  add_executable(cfx_spec_tests tests/spec_tests.c)
  target_link_libraries(cfx_spec_tests PRIVATE cfx)
  target_include_directories(cfx_spec_tests PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  target_compile_definitions(cfx_spec_tests PRIVATE
    CFX_SOURCE_DIR="${CMAKE_CURRENT_SOURCE_DIR}/.."
    CFX_SPEC_FIXTURE_MANIFEST="${cfx_spec_manifest}"
  )
  add_test(NAME cfx_spec_tests COMMAND cfx_spec_tests)

  # The shared fuzz corpus is replayed from a manifest so the C test does not
  # depend on a platform directory API. Every regular file is listed; the test
  # selects the grammar from the extension with CFX as the default.
  set(cfx_fuzz_dir "${CMAKE_CURRENT_SOURCE_DIR}/../tests/fixtures/fuzz")
  if(NOT IS_DIRECTORY "${cfx_fuzz_dir}")
    message(FATAL_ERROR "Missing fuzz seed directory: ${cfx_fuzz_dir}")
  endif()
  get_filename_component(cfx_fuzz_dir "${cfx_fuzz_dir}" REALPATH)
  file(GLOB_RECURSE cfx_fuzz_seed_files CONFIGURE_DEPENDS LIST_DIRECTORIES false
    "${cfx_fuzz_dir}/*")
  if(NOT cfx_fuzz_seed_files)
    message(FATAL_ERROR "No fuzz seed files in ${cfx_fuzz_dir}")
  endif()
  list(SORT cfx_fuzz_seed_files)
  set(cfx_fuzz_manifest "${CMAKE_CURRENT_BINARY_DIR}/fuzz-seeds.txt")
  file(WRITE "${cfx_fuzz_manifest}" "")
  foreach(seed IN LISTS cfx_fuzz_seed_files)
    file(RELATIVE_PATH seed_relative "${cfx_fuzz_dir}" "${seed}")
    string(REPLACE "\\" "/" seed_relative "${seed_relative}")
    file(APPEND "${cfx_fuzz_manifest}" "${seed_relative}\n")
  endforeach()

  add_executable(cfx_fuzz_seeds tests/fuzz_seed_test.c)
  target_link_libraries(cfx_fuzz_seeds PRIVATE cfx)
  target_include_directories(cfx_fuzz_seeds PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  target_compile_definitions(cfx_fuzz_seeds PRIVATE
    CFX_SOURCE_DIR="${CMAKE_CURRENT_SOURCE_DIR}/.."
    CFX_FUZZ_SEED_MANIFEST="${cfx_fuzz_manifest}"
  )
  add_test(NAME cfx_fuzz_seeds COMMAND cfx_fuzz_seeds)

  add_executable(cfx_abi_header_test ../abi/tests/header_test.c)
  target_link_libraries(cfx_abi_header_test PRIVATE cfx)
  target_include_directories(cfx_abi_header_test PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  add_test(NAME cfx_abi_header COMMAND cfx_abi_header_test)

  add_executable(cfx_abi_exports_test ../abi/tests/abi_exports_test.c)
  target_link_libraries(cfx_abi_exports_test PRIVATE cfx)
  target_include_directories(cfx_abi_exports_test PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  add_test(NAME cfx_abi_exports COMMAND cfx_abi_exports_test)

  foreach(test_target IN ITEMS
      cfx_abi_misuse_test cfx_api_test cfx_file_test cfx_numeric_test
      cfx_alloc_failure_test cfx_spec_tests cfx_fuzz_seeds cfx_abi_header_test
      cfx_abi_exports_test)
    cfx_enable_test_assertions(${test_target})
  endforeach()
endif()

if(CFX_BUILD_BENCHMARKS)
  add_executable(cfx_bench benchmarks/bench.c)
  target_link_libraries(cfx_bench PRIVATE cfx)
  target_include_directories(cfx_bench PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  if(UNIX)
    target_link_libraries(cfx_bench PRIVATE m)
  endif()
endif()
