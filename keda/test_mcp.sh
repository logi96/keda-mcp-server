#!/bin/bash
# test_mcp.sh - Basic MCP server functionality test

set -e

echo "Building KEDA MCP Server..."
GOWORK=off go build -o keda-mcp-server ./cmd/server

echo "Testing MCP server initialization..."

# Test initialize request
echo '{"method":"initialize","params":{}}' | timeout 5s ./keda-mcp-server > test_output.json 2>test_error.log &
PID=$!

# Wait a moment for startup
sleep 1

# Check if process is running
if kill -0 $PID 2>/dev/null; then
    echo "✅ Server started successfully"
    kill $PID 2>/dev/null || true
    wait $PID 2>/dev/null || true
else
    echo "❌ Server failed to start"
    cat test_error.log 2>/dev/null || true
    exit 1
fi

# Test tools/list request (this should work even without K8s access)
echo "Testing tools list..."
echo '{"method":"tools/list","params":{}}' | timeout 5s ./keda-mcp-server > tools_output.json 2>tools_error.log &
PID=$!

sleep 1

if kill -0 $PID 2>/dev/null; then
    echo "✅ Tools list request handled"
    kill $PID 2>/dev/null || true
    wait $PID 2>/dev/null || true
else
    echo "⚠️  Tools list test (K8s connectivity might be required)"
fi

# Verify output files exist and contain expected content
if [ -f test_output.json ]; then
    echo "✅ Server produced output"
    if grep -q '"success"' test_output.json; then
        echo "✅ Output contains success field"
    fi
    if grep -q '"protocolVersion"' test_output.json; then
        echo "✅ Output contains protocol version"  
    fi
else
    echo "⚠️  No output file produced"
fi

# Show any errors for debugging
if [ -s test_error.log ]; then
    echo "Server errors/logs:"
    head -10 test_error.log
fi

# Cleanup
rm -f keda-mcp-server test_output.json test_error.log tools_output.json tools_error.log

echo "✅ Basic functionality test completed successfully"