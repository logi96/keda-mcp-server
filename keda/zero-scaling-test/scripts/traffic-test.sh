#!/bin/bash

# KEDA Zero Scaling Traffic Testing Script
# ========================================
# Generates traffic patterns for testing KEDA zero scaling behavior
# 
# Traffic Patterns:
# - Traffic1: Pod C (entry) -> Pod D (chain) - interconnected scaling
# - Traffic2: Pod E (independent) - standalone scaling
# - Persistent: Pod A & B - baseline load testing

set -euo pipefail

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
PURPLE='\033[0;35m'
NC='\033[0m'

# Configuration
NAMESPACE="${NAMESPACE:-default}"
DURATION="${DURATION:-60}"
REQUESTS_PER_SECOND="${REQUESTS_PER_SECOND:-10}"
CONCURRENT_USERS="${CONCURRENT_USERS:-5}"

# Service endpoints
PERSISTENT_A="persistent-app-a-service.${NAMESPACE}.svc.cluster.local:8080"
PERSISTENT_B="persistent-app-b-service.${NAMESPACE}.svc.cluster.local:8081"
ZERO_APP_C="zero-app-c-service.${NAMESPACE}.svc.cluster.local:8082"
ZERO_APP_D="zero-app-d-service.${NAMESPACE}.svc.cluster.local:8083"
ZERO_APP_E="zero-app-e-service.${NAMESPACE}.svc.cluster.local:8084"

print_status() {
    echo -e "${GREEN}[INFO]${NC} $1"
}

print_warning() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

print_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

print_traffic() {
    echo -e "${PURPLE}[TRAFFIC]${NC} $1"
}

# Function to check if pods are ready
check_pod_readiness() {
    local app_name="$1"
    local expected_replicas="$2"
    
    local current_replicas
    current_replicas=$(kubectl get deployment "$app_name" -n "$NAMESPACE" -o jsonpath='{.status.readyReplicas}' 2>/dev/null || echo "0")
    
    if [ "$current_replicas" -ge "$expected_replicas" ]; then
        return 0
    else
        return 1
    fi
}

# Function to wait for pod scaling
wait_for_scaling() {
    local app_name="$1"
    local target_replicas="$2"
    local timeout="${3:-120}"
    
    print_status "Waiting for $app_name to scale to $target_replicas replicas..."
    
    local count=0
    while [ $count -lt $timeout ]; do
        if check_pod_readiness "$app_name" "$target_replicas"; then
            print_status "$app_name is ready with $target_replicas replicas"
            return 0
        fi
        
        sleep 1
        ((count++))
        
        if [ $((count % 10)) -eq 0 ]; then
            local current
            current=$(kubectl get deployment "$app_name" -n "$NAMESPACE" -o jsonpath='{.status.readyReplicas}' 2>/dev/null || echo "0")
            print_status "$app_name: $current/$target_replicas replicas ready (${count}s elapsed)"
        fi
    done
    
    print_warning "Timeout waiting for $app_name to scale"
    return 1
}

# Function to generate traffic using curl
generate_curl_traffic() {
    local endpoint="$1"
    local name="$2"
    local duration="$3"
    local rps="$4"
    
    print_traffic "Starting $name traffic to $endpoint for ${duration}s at ${rps} RPS"
    
    # Create a curl test pod
    local test_pod="traffic-generator-$(date +%s)"
    
    kubectl run "$test_pod" \
        --image=curlimages/curl \
        --rm -i \
        --restart=Never \
        --namespace="$NAMESPACE" \
        --command -- /bin/sh -c "
        echo 'Starting traffic generation for $name'
        end_time=\$(($(date +%s) + $duration))
        request_count=0
        success_count=0
        
        while [ $(date +%s) -lt \$end_time ]; do
            for i in \$(seq 1 $rps); do
                if curl -s --max-time 5 http://$endpoint/ > /dev/null 2>&1; then
                    success_count=\$((success_count + 1))
                fi
                request_count=\$((request_count + 1))
            done
            sleep 1
        done
        
        echo \"$name Traffic Summary:\"
        echo \"Total Requests: \$request_count\"
        echo \"Successful: \$success_count\"
        echo \"Success Rate: \$((\$success_count * 100 / \$request_count))%\"
        " 2>/dev/null &
    
    # Return the background process ID
    echo $!
}

# Function to generate parallel traffic
generate_parallel_traffic() {
    local endpoint="$1"
    local name="$2"
    local duration="$3"
    local concurrent="$4"
    
    print_traffic "Starting $concurrent concurrent streams for $name (${duration}s)"
    
    local pids=()
    
    for i in $(seq 1 "$concurrent"); do
        generate_curl_traffic "$endpoint" "$name-$i" "$duration" "$REQUESTS_PER_SECOND" &
        pids+=($!)
        sleep 0.5  # Stagger start times
    done
    
    # Wait for all traffic to complete
    for pid in "${pids[@]}"; do
        wait "$pid" 2>/dev/null || true
    done
}

# Function to test Traffic Pattern 1 (C -> D chain)
test_traffic_pattern_1() {
    print_status "=== Testing Traffic Pattern 1: Chain Scaling (C -> D) ==="
    
    # First, generate traffic to Pod C
    print_traffic "Phase 1: Triggering Pod C scaling"
    generate_parallel_traffic "$ZERO_APP_C" "Traffic1-Entry" 30 2 &
    local phase1_pid=$!
    
    # Wait for Pod C to scale up
    wait_for_scaling "zero-app-c" 1 60
    
    # Then generate traffic that should trigger Pod D through C
    print_traffic "Phase 2: Triggering chain reaction to Pod D"
    generate_parallel_traffic "$ZERO_APP_C/api/call-pod-d" "Traffic1-Chain" 30 3 &
    local phase2_pid=$!
    
    # Monitor both pods
    wait_for_scaling "zero-app-d" 1 60
    
    # Wait for traffic to complete
    wait "$phase1_pid" 2>/dev/null || true
    wait "$phase2_pid" 2>/dev/null || true
    
    print_status "Traffic Pattern 1 completed"
}

# Function to test Traffic Pattern 2 (E independent)
test_traffic_pattern_2() {
    print_status "=== Testing Traffic Pattern 2: Independent Scaling (E) ==="
    
    # Generate independent traffic to Pod E
    print_traffic "Triggering Pod E independent scaling"
    generate_parallel_traffic "$ZERO_APP_E" "Traffic2-Independent" "$DURATION" "$CONCURRENT_USERS" &
    local traffic_pid=$!
    
    # Wait for Pod E to scale up
    wait_for_scaling "zero-app-e" 1 60
    
    # Wait for traffic to complete
    wait "$traffic_pid" 2>/dev/null || true
    
    print_status "Traffic Pattern 2 completed"
}

# Function to test persistent workload baseline
test_persistent_baseline() {
    print_status "=== Testing Persistent Workload Baseline ==="
    
    # Test Pod A
    print_traffic "Testing Pod A (Persistent Standard)"
    generate_parallel_traffic "$PERSISTENT_A" "Persistent-A" 20 2 &
    local pod_a_pid=$!
    
    # Test Pod B
    print_traffic "Testing Pod B (Persistent Performance)"
    generate_parallel_traffic "$PERSISTENT_B/status/200" "Persistent-B" 20 2 &
    local pod_b_pid=$!
    
    # Wait for both to complete
    wait "$pod_a_pid" 2>/dev/null || true
    wait "$pod_b_pid" 2>/dev/null || true
    
    print_status "Persistent workload baseline completed"
}

# Function to monitor scaling behavior
monitor_scaling() {
    print_status "=== Monitoring Scaling Behavior ==="
    
    local duration="${1:-60}"
    local interval="${2:-5}"
    local count=0
    
    print_status "Monitoring for ${duration}s (checking every ${interval}s)"
    
    while [ $count -lt $duration ]; do
        echo ""
        echo -e "${BLUE}=== Scaling Status (${count}s) ===${NC}"
        
        # Show deployment status
        kubectl get deployments -n "$NAMESPACE" -o custom-columns=\
"NAME:.metadata.name,READY:.status.readyReplicas,DESIRED:.spec.replicas,UP-TO-DATE:.status.updatedReplicas"
        
        echo ""
        echo -e "${BLUE}=== Pod Status ===${NC}"
        kubectl get pods -n "$NAMESPACE" --show-labels
        
        sleep "$interval"
        count=$((count + interval))
    done
}

# Function to generate comprehensive load test
comprehensive_load_test() {
    print_status "=== Comprehensive Load Test ==="
    
    # Phase 1: Baseline persistent load
    print_status "Phase 1: Baseline persistent workload"
    test_persistent_baseline &
    local baseline_pid=$!
    
    sleep 10
    
    # Phase 2: Traffic Pattern 1 (Chain)
    print_status "Phase 2: Chain scaling pattern"
    test_traffic_pattern_1 &
    local pattern1_pid=$!
    
    sleep 15
    
    # Phase 3: Traffic Pattern 2 (Independent)
    print_status "Phase 3: Independent scaling pattern"
    test_traffic_pattern_2 &
    local pattern2_pid=$!
    
    # Phase 4: Monitor everything
    monitor_scaling 90 10 &
    local monitor_pid=$!
    
    # Wait for all phases to complete
    print_status "Waiting for all phases to complete..."
    wait "$baseline_pid" 2>/dev/null || true
    wait "$pattern1_pid" 2>/dev/null || true
    wait "$pattern2_pid" 2>/dev/null || true
    
    # Stop monitoring
    kill "$monitor_pid" 2>/dev/null || true
    
    print_status "Comprehensive load test completed"
}

# Function to show final scaling report
show_scaling_report() {
    print_status "=== Final Scaling Report ==="
    
    echo ""
    echo -e "${BLUE}Deployment Status:${NC}"
    kubectl get deployments -n "$NAMESPACE" -o wide
    
    echo ""
    echo -e "${BLUE}Service Endpoints:${NC}"
    kubectl get services -n "$NAMESPACE" -o wide
    
    echo ""
    echo -e "${BLUE}Pod Distribution by Node:${NC}"
    kubectl get pods -n "$NAMESPACE" -o wide --sort-by='{.spec.nodeName}'
    
    echo ""
    echo -e "${BLUE}Resource Utilization:${NC}"
    kubectl top pods -n "$NAMESPACE" 2>/dev/null || echo "Metrics not available (install metrics-server)"
    
    echo ""
    echo -e "${YELLOW}Expected Behavior:${NC}"
    echo "- Persistent Apps (A, B): Should always have 1 replica"
    echo "- Zero Apps (C, D, E): Should scale from 0 to N based on traffic"
    echo "- Traffic1 Chain: C should trigger D scaling"
    echo "- Traffic2 Independent: E should scale independently"
}

# Function to cleanup test resources
cleanup_test_resources() {
    print_status "Cleaning up test resources..."
    
    # Delete any remaining test pods
    kubectl delete pod -n "$NAMESPACE" -l app=traffic-generator --ignore-not-found=true
    
    print_status "Cleanup completed"
}

# Function to show usage
show_usage() {
    echo "Usage: $0 [OPTIONS] [TEST_TYPE]"
    echo ""
    echo "Test Types:"
    echo "  baseline         Test persistent workloads only"
    echo "  pattern1         Test Traffic Pattern 1 (Chain: C -> D)"
    echo "  pattern2         Test Traffic Pattern 2 (Independent: E)"
    echo "  comprehensive    Run all test patterns (default)"
    echo "  monitor          Monitor scaling behavior only"
    echo ""
    echo "Options:"
    echo "  -h, --help               Show this help message"
    echo "  -n, --namespace          Kubernetes namespace (default: default)"
    echo "  -d, --duration           Test duration in seconds (default: 60)"
    echo "  -r, --requests-per-sec   Requests per second (default: 10)"
    echo "  -c, --concurrent         Concurrent users (default: 5)"
    echo "  -m, --monitor-only       Only monitor, don't generate traffic"
    echo ""
    echo "Environment Variables:"
    echo "  NAMESPACE=<namespace>        Override default namespace"
    echo "  DURATION=<seconds>           Test duration"
    echo "  REQUESTS_PER_SECOND=<rps>    Traffic rate"
    echo "  CONCURRENT_USERS=<count>     Concurrent streams"
    echo ""
    echo "Examples:"
    echo "  $0                           # Comprehensive test"
    echo "  $0 pattern1                  # Test chain scaling only"
    echo "  $0 -d 120 -r 20             # 2-minute test at 20 RPS"
    echo "  $0 monitor                   # Monitor scaling behavior"
}

# Main execution
main() {
    local test_type="comprehensive"
    local monitor_only=false
    
    # Parse command line arguments
    while [[ $# -gt 0 ]]; do
        case $1 in
            -h|--help)
                show_usage
                exit 0
                ;;
            -n|--namespace)
                NAMESPACE="$2"
                shift 2
                ;;
            -d|--duration)
                DURATION="$2"
                shift 2
                ;;
            -r|--requests-per-sec)
                REQUESTS_PER_SECOND="$2"
                shift 2
                ;;
            -c|--concurrent)
                CONCURRENT_USERS="$2"
                shift 2
                ;;
            -m|--monitor-only)
                monitor_only=true
                shift
                ;;
            baseline|pattern1|pattern2|comprehensive|monitor)
                test_type="$1"
                shift
                ;;
            *)
                print_error "Unknown option: $1"
                show_usage
                exit 1
                ;;
        esac
    done
    
    echo -e "${BLUE}=============================================${NC}"
    echo -e "${BLUE} KEDA Zero Scaling Traffic Testing Tool    ${NC}"
    echo -e "${BLUE}=============================================${NC}"
    
    print_status "Configuration:"
    echo "  Namespace: $NAMESPACE"
    echo "  Test Type: $test_type"
    echo "  Duration: ${DURATION}s"
    echo "  Requests/sec: $REQUESTS_PER_SECOND"
    echo "  Concurrent: $CONCURRENT_USERS"
    echo ""
    
    # Setup cleanup trap
    trap cleanup_test_resources EXIT
    
    # Execute test based on type
    case "$test_type" in
        baseline)
            test_persistent_baseline
            ;;
        pattern1)
            test_traffic_pattern_1
            ;;
        pattern2)
            test_traffic_pattern_2
            ;;
        comprehensive)
            if [ "$monitor_only" = true ]; then
                monitor_scaling "$DURATION" 5
            else
                comprehensive_load_test
            fi
            ;;
        monitor)
            monitor_scaling "$DURATION" 5
            ;;
        *)
            print_error "Unknown test type: $test_type"
            show_usage
            exit 1
            ;;
    esac
    
    # Show final report
    show_scaling_report
    
    print_status "Traffic testing completed!"
}

# Execute main function with all arguments
main "$@"