# KEDA Zero Scaling Test Execution Guide

## Overview

This guide provides step-by-step instructions for executing comprehensive KEDA zero scaling tests using the advanced testing framework. Follow these procedures to validate KEDA functionality, measure performance, and ensure proper scaling behavior.

## Pre-Execution Checklist

### Environment Requirements
- [ ] Kubernetes cluster running (v1.20+)
- [ ] KEDA operator installed (v2.8+)
- [ ] kubectl configured and accessible
- [ ] Python 3.8+ with pip available
- [ ] 5-pod deployment running (Pods A, B, C, D, E)
- [ ] HTTPScaledObjects configured for zero scaling pods
- [ ] Sufficient cluster resources (4+ CPU cores, 8GB+ memory)

### Verification Commands
```bash
# Check cluster status
kubectl cluster-info

# Verify KEDA installation
kubectl get crd scaledobjects.keda.sh

# Check pod deployments
kubectl get deployments -n default

# Verify services
kubectl get services -n default

# Check KEDA operator
kubectl get pods -n keda-system
```

## Test Execution Procedures

### Phase 1: Environment Validation (5 minutes)

#### 1.1 Install Dependencies
```bash
cd /path/to/zero-scaling-test/scripts
pip install -r requirements.txt
```

#### 1.2 Validate Environment
```bash
./run-tests.sh --validate-only
```

**Expected Output:**
```
✓ Environment validation passed
- Kubernetes cluster accessible
- Namespace 'default' exists
- Required deployments found
- KEDA CRDs installed
- Services accessible
```

#### 1.3 Check Initial State
```bash
# Verify zero replicas for scaling pods
kubectl get deployments -n default -l scaling-type=zero-scaling

# Should show:
# NAME         READY   UP-TO-DATE   AVAILABLE
# zero-app-c   0/0     0            0
# zero-app-d   0/0     0            0
# zero-app-e   0/0     0            0
```

### Phase 2: Quick Validation Test (5 minutes)

#### 2.1 Execute Quick Test
```bash
./run-tests.sh quick -v -o ./test-results
```

#### 2.2 Monitor Execution
Watch the test progress in real-time:
```bash
# In another terminal
watch -n 5 'kubectl get deployments -n default'
```

#### 2.3 Validate Results
Check that:
- [ ] Baseline persistent workload (Pods A & B) remains stable
- [ ] Zero scaling pods (C, D, E) scale up during traffic
- [ ] Success rate > 90%
- [ ] No critical errors in output

**Expected Metrics:**
- Total requests: 100-500
- Success rate: > 90%
- Average response time: < 5s
- Cold start events: 3-5

### Phase 3: Traffic Pattern Validation (15 minutes)

#### 3.1 Test Traffic Pattern 1 (Chain Scaling)
```bash
python3 advanced-traffic-generator.py \
  --pattern traffic1_chain \
  --duration 120 \
  --rps 10 \
  --concurrent 5 \
  --namespace default
```

**Validation Points:**
- [ ] Pod C scales up first (within 30 seconds)
- [ ] Pod D scales up after Pod C (chain reaction)
- [ ] Both pods handle traffic successfully
- [ ] Response times remain acceptable (< 10s P95)

#### 3.2 Test Traffic Pattern 2 (Independent Scaling)
```bash
python3 advanced-traffic-generator.py \
  --pattern traffic2_independent \
  --duration 120 \
  --rps 15 \
  --concurrent 5 \
  --namespace default
```

**Validation Points:**
- [ ] Pod E scales up independently
- [ ] No impact on Pods C & D scaling
- [ ] Response times consistent
- [ ] No cross-pod interference

#### 3.3 Test Complex Mixed Patterns
```bash
python3 advanced-traffic-generator.py \
  --pattern complex_mixed \
  --duration 180 \
  --rps 20 \
  --concurrent 8 \
  --namespace default
```

**Validation Points:**
- [ ] All patterns execute simultaneously
- [ ] No resource contention issues
- [ ] Scaling decisions remain isolated
- [ ] Overall performance maintained

### Phase 4: Performance Benchmarking (45 minutes)

#### 4.1 Baseline Performance Test
```bash
python3 performance-benchmarker.py \
  --patterns baseline \
  --namespace default \
  --output-dir ./benchmark-results
```

**Collect baseline metrics for:**
- Persistent workload response times
- Resource utilization patterns
- Throughput capabilities
- Error rates under normal load

#### 4.2 Zero Scaling Performance Test
```bash
python3 performance-benchmarker.py \
  --patterns zero_scaling \
  --namespace default \
  --output-dir ./benchmark-results
```

**Measure zero scaling performance:**
- Time to first scale (target: < 30s)
- Cold start duration (target: < 10s)
- Scaling stability time
- Resource efficiency during scaling

#### 4.3 Stress Testing
```bash
python3 performance-benchmarker.py \
  --patterns stress_test \
  --namespace default \
  --output-dir ./benchmark-results
```

**Validate under high load:**
- Maximum throughput capacity
- Resource limit behavior
- Scaling upper bounds
- Error handling under stress

#### 4.4 Spike Testing
```bash
python3 performance-benchmarker.py \
  --patterns spike_test \
  --namespace default \
  --output-dir ./benchmark-results
```

**Test sudden load bursts:**
- Rapid scaling response
- Traffic queuing behavior
- Recovery time after spike
- Resource allocation efficiency

### Phase 5: Real-time Monitoring Validation (30 minutes)

#### 5.1 Start Background Monitoring
```bash
python3 keda-monitor.py \
  --namespace default \
  --duration 1800 \
  --dashboard \
  --export-interval 300 &
```

#### 5.2 Execute Load While Monitoring
```bash
# Run traffic generation in parallel
python3 advanced-traffic-generator.py \
  --pattern all \
  --duration 600 \
  --rps 25 \
  --concurrent 10 \
  --namespace default
```

#### 5.3 Monitor Dashboard
Access the real-time dashboard to observe:
- [ ] Scaling events in real-time
- [ ] Performance metrics updates
- [ ] Resource utilization changes
- [ ] Error rates and patterns

### Phase 6: Comprehensive Integration Test (30 minutes)

#### 6.1 Execute Full Test Suite
```bash
./run-tests.sh comprehensive \
  --namespace default \
  --output-dir ./comprehensive-results \
  --verbose
```

This executes all test components in a coordinated manner:
- Environment validation
- Traffic pattern tests
- Performance benchmarks
- Monitoring validation
- Results aggregation

#### 6.2 Monitor Test Progress
```bash
# Monitor scaling events
kubectl get events -n default --watch | grep -E "(Scaled|Created|Started)"

# Monitor pod status
watch -n 10 'kubectl get pods -n default -o wide'

# Monitor resource usage
kubectl top pods -n default
```

### Phase 7: Chaos Testing (20 minutes)

#### 7.1 Execute Chaos Traffic Patterns
```bash
python3 advanced-traffic-generator.py \
  --pattern chaos_random \
  --duration 600 \
  --chaos \
  --namespace default
```

#### 7.2 Validate Robustness
Monitor system behavior under chaotic conditions:
- [ ] Scaling responds to random patterns
- [ ] No crashes or failures
- [ ] Performance degrades gracefully
- [ ] Recovery after chaos period

## Validation Criteria

### Success Criteria

#### Performance Thresholds
- **Cold Start Time**: < 10 seconds (95th percentile)
- **Zero to Scale Time**: < 30 seconds
- **Success Rate**: > 95% across all patterns
- **P95 Response Time**: < 5 seconds under normal load
- **P99 Response Time**: < 15 seconds under normal load
- **Error Rate**: < 5% during steady state

#### Scaling Behavior
- **Traffic1 Chain**: C scales before D, correct sequencing
- **Traffic2 Independent**: E scales without affecting C/D
- **Scale Down**: Pods scale to zero after traffic stops (< 5 minutes)
- **Resource Efficiency**: CPU/Memory usage within expected bounds
- **No Resource Leaks**: Clean scaling up and down

#### Monitoring & Observability
- **Event Tracking**: All scaling events captured accurately
- **Metric Collection**: Performance data collected continuously
- **Dashboard Functionality**: Real-time updates working correctly
- **Export Capability**: Results exported in multiple formats

### Failure Investigation

#### Common Failure Patterns
1. **Scaling Timeout**: Pods don't scale within expected time
   - Check KEDA operator logs
   - Verify HTTPScaledObject configuration
   - Check resource availability

2. **High Error Rates**: > 5% request failures
   - Examine application logs
   - Check readiness/liveness probes
   - Verify service connectivity

3. **Performance Degradation**: Response times exceed thresholds
   - Check resource constraints
   - Monitor node capacity
   - Verify network latency

4. **Scaling Instability**: Frequent scale up/down cycles
   - Review KEDA trigger thresholds
   - Check stabilization windows
   - Examine traffic patterns

#### Debugging Commands
```bash
# Check KEDA operator status
kubectl logs -n keda-system -l app=keda-operator --tail=100

# Examine ScaledObject status
kubectl describe scaledobject -n default

# Check HPA status
kubectl get hpa -n default -o yaml

# Review pod events
kubectl describe pods -n default -l scaling-type=zero-scaling

# Check resource usage
kubectl top nodes
kubectl top pods -n default
```

## Post-Execution Analysis

### Report Review
1. **Performance Reports**: Analyze benchmark results for trends
2. **Monitoring Data**: Review scaling event timelines
3. **Error Analysis**: Investigate any failures or anomalies
4. **Resource Usage**: Validate efficient resource utilization

### Results Documentation
Create a comprehensive test report including:
- Test execution summary
- Performance metrics analysis
- Scaling behavior validation
- Identified issues and resolutions
- Recommendations for optimization

### Continuous Improvement
- Update test thresholds based on results
- Enhance test coverage for edge cases
- Optimize KEDA configuration based on findings
- Schedule regular test execution

## Automation Integration

### CI/CD Pipeline Integration
```yaml
# Example GitHub Actions workflow
name: KEDA Zero Scaling Tests
on:
  schedule:
    - cron: '0 2 * * *'  # Daily at 2 AM
  workflow_dispatch:

jobs:
  keda-tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - name: Setup kubectl
        uses: azure/setup-kubectl@v3
      - name: Run KEDA tests
        run: |
          cd zero-scaling-test/scripts
          ./run-tests.sh comprehensive --output-dir ./results
      - name: Upload results
        uses: actions/upload-artifact@v3
        with:
          name: keda-test-results
          path: ./results/
```

### Scheduled Execution
```bash
# Add to crontab for regular execution
0 2 * * * cd /path/to/scripts && ./run-tests.sh quick >> /var/log/keda-tests.log 2>&1
```

This comprehensive test execution guide ensures thorough validation of KEDA zero scaling functionality while providing clear procedures for identifying and resolving issues.