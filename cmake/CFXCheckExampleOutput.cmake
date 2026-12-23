# Run native examples without requiring Python in C/C++ SDK builds.
execute_process(COMMAND "${EXAMPLE}" RESULT_VARIABLE status OUTPUT_VARIABLE actual
  ERROR_VARIABLE error)
if(NOT status STREQUAL "0")
  message(FATAL_ERROR "Example failed (${status}): ${error}")
endif()
file(READ "${FIXTURE}" expected)
if(WIN32)
  string(REPLACE "\r\n" "\n" actual "${actual}")
endif()
if(NOT actual STREQUAL expected)
  message(FATAL_ERROR "Example output differs from ${FIXTURE}\nExpected: [${expected}]\nActual: [${actual}]")
endif()
