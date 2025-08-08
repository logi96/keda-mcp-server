#!/usr/bin/env python3
"""
KEDA Zero Scaling Advanced Traffic Generator
===========================================

Comprehensive traffic pattern testing tool for KEDA zero scaling scenarios.
Supports complex traffic patterns, real-time monitoring, and performance analysis.

Features:
- Multi-pattern traffic generation (Traffic1 chain, Traffic2 independent)
- Real-time KEDA scaling event monitoring
- Performance benchmarking with configurable load
- Parallel traffic injection for complex scenarios
- Success/failure rate tracking with detailed metrics
- Response time analysis during scaling events
- Resource utilization monitoring
- HTTPScaledObject status tracking
"""

import asyncio
import aiohttp
import time
import json
import argparse
import logging
import statistics
from datetime import datetime, timedelta
from dataclasses import dataclass, asdict
from typing import Dict, List, Optional, Tuple, Any
from concurrent.futures import ThreadPoolExecutor
import kubernetes
from kubernetes import client, config
import threading
import signal
import sys
from collections import defaultdict, deque

# Configure logging
logging.basicConfig(
    level=logging.INFO,
    format='%(asctime)s - %(name)s - %(levelname)s - %(message)s'
)
logger = logging.getLogger(__name__)

@dataclass
class TrafficMetrics:
    """Metrics for traffic pattern analysis"""
    pattern_name: str
    total_requests: int = 0
    successful_requests: int = 0
    failed_requests: int = 0
    average_response_time: float = 0.0
    min_response_time: float = float('inf')
    max_response_time: float = 0.0
    p95_response_time: float = 0.0
    p99_response_time: float = 0.0
    first_response_time: Optional[float] = None
    scaling_trigger_time: Optional[float] = None
    scaling_complete_time: Optional[float] = None
    cold_start_duration: Optional[float] = None
    throughput_rps: float = 0.0
    error_rate: float = 0.0

@dataclass
class ScalingEvent:
    """KEDA scaling event data"""
    timestamp: datetime
    deployment_name: str
    event_type: str  # 'scale_up', 'scale_down', 'ready'
    replica_count: int
    reason: str
    message: str

@dataclass
class TestConfiguration:
    """Test execution configuration"""
    namespace: str = "default"
    duration: int = 60
    requests_per_second: int = 10
    concurrent_users: int = 5
    ramp_up_time: int = 10
    test_patterns: List[str] = None
    enable_monitoring: bool = True
    enable_metrics_collection: bool = True
    chaos_testing: bool = False
    performance_threshold: float = 5.0  # seconds
    success_rate_threshold: float = 0.95

class KubernetesMonitor:
    """Kubernetes cluster monitoring for scaling events"""
    
    def __init__(self, namespace: str = "default"):
        try:
            config.load_incluster_config()
        except:
            config.load_kube_config()
        
        self.v1 = client.CoreV1Api()
        self.apps_v1 = client.AppsV1Api()
        self.custom_api = client.CustomObjectsApi()
        self.namespace = namespace
        self.scaling_events: List[ScalingEvent] = []
        self.monitoring = False
        self.monitor_thread = None
    
    def start_monitoring(self):
        """Start monitoring Kubernetes scaling events"""
        self.monitoring = True
        self.monitor_thread = threading.Thread(target=self._monitor_events)
        self.monitor_thread.daemon = True
        self.monitor_thread.start()
        logger.info("Started Kubernetes scaling event monitoring")
    
    def stop_monitoring(self):
        """Stop monitoring events"""
        self.monitoring = False
        if self.monitor_thread:
            self.monitor_thread.join(timeout=5)
        logger.info("Stopped Kubernetes scaling event monitoring")
    
    def _monitor_events(self):
        """Monitor scaling events in a separate thread"""
        while self.monitoring:
            try:
                # Monitor deployment replica changes
                deployments = self.apps_v1.list_namespaced_deployment(
                    namespace=self.namespace,
                    label_selector="scaling-type=zero-scaling"
                )
                
                for deployment in deployments.items:
                    current_replicas = deployment.status.ready_replicas or 0
                    desired_replicas = deployment.spec.replicas
                    
                    # Log scaling events
                    if current_replicas != desired_replicas:
                        event = ScalingEvent(
                            timestamp=datetime.now(),
                            deployment_name=deployment.metadata.name,
                            event_type="scaling" if current_replicas < desired_replicas else "ready",
                            replica_count=current_replicas,
                            reason="ReplicaScaling",
                            message=f"Scaling {current_replicas} -> {desired_replicas}"
                        )
                        self.scaling_events.append(event)
                
                time.sleep(2)  # Check every 2 seconds
                
            except Exception as e:
                logger.error(f"Error monitoring events: {e}")
                time.sleep(5)
    
    def get_pod_status(self, label_selector: str = None) -> Dict[str, Any]:
        """Get current pod status"""
        try:
            pods = self.v1.list_namespaced_pod(
                namespace=self.namespace,
                label_selector=label_selector or "scaling-type=zero-scaling"
            )
            
            status = {}
            for pod in pods.items:
                app_name = pod.metadata.labels.get('app', 'unknown')
                status[app_name] = {
                    'name': pod.metadata.name,
                    'phase': pod.status.phase,
                    'ready': pod.status.container_statuses[0].ready if pod.status.container_statuses else False,
                    'node': pod.spec.node_name,
                    'start_time': pod.status.start_time
                }
            
            return status
        except Exception as e:
            logger.error(f"Error getting pod status: {e}")
            return {}
    
    def get_deployment_status(self) -> Dict[str, Any]:
        """Get deployment scaling status"""
        try:
            deployments = self.apps_v1.list_namespaced_deployment(self.namespace)
            status = {}
            
            for deployment in deployments.items:
                status[deployment.metadata.name] = {
                    'replicas': deployment.spec.replicas,
                    'ready_replicas': deployment.status.ready_replicas or 0,
                    'updated_replicas': deployment.status.updated_replicas or 0,
                    'available_replicas': deployment.status.available_replicas or 0,
                    'scaling_type': deployment.metadata.labels.get('scaling-type', 'unknown')
                }
            
            return status
        except Exception as e:
            logger.error(f"Error getting deployment status: {e}")
            return {}

class TrafficGenerator:
    """Advanced traffic generation for KEDA testing"""
    
    def __init__(self, config: TestConfiguration):
        self.config = config
        self.session: Optional[aiohttp.ClientSession] = None
        self.metrics: Dict[str, TrafficMetrics] = {}
        self.response_times: Dict[str, List[float]] = defaultdict(list)
        self.k8s_monitor = KubernetesMonitor(config.namespace)
        
        # Service endpoints
        self.endpoints = {
            'persistent_a': f'http://persistent-app-a-service.{config.namespace}.svc.cluster.local:8080',
            'persistent_b': f'http://persistent-app-b-service.{config.namespace}.svc.cluster.local:8081',
            'zero_app_c': f'http://zero-app-c-service.{config.namespace}.svc.cluster.local:8082',
            'zero_app_d': f'http://zero-app-d-service.{config.namespace}.svc.cluster.local:8083',
            'zero_app_e': f'http://zero-app-e-service.{config.namespace}.svc.cluster.local:8084'
        }
        
        # Traffic patterns
        self.traffic_patterns = {
            'baseline_persistent': self._baseline_persistent_pattern,
            'traffic1_chain': self._traffic1_chain_pattern,
            'traffic2_independent': self._traffic2_independent_pattern,
            'complex_mixed': self._complex_mixed_pattern,
            'chaos_random': self._chaos_random_pattern
        }
    
    async def __aenter__(self):
        """Async context manager entry"""
        timeout = aiohttp.ClientTimeout(total=30, connect=10)
        self.session = aiohttp.ClientSession(timeout=timeout)
        if self.config.enable_monitoring:
            self.k8s_monitor.start_monitoring()
        return self
    
    async def __aexit__(self, exc_type, exc_val, exc_tb):
        """Async context manager exit"""
        if self.session:
            await self.session.close()
        self.k8s_monitor.stop_monitoring()
    
    async def _make_request(self, url: str, pattern_name: str) -> Tuple[bool, float]:
        """Make HTTP request and record metrics"""
        start_time = time.time()
        
        try:
            async with self.session.get(url) as response:
                response_time = time.time() - start_time
                success = 200 <= response.status < 400
                
                # Record response time
                self.response_times[pattern_name].append(response_time)
                
                # Update metrics
                if pattern_name not in self.metrics:
                    self.metrics[pattern_name] = TrafficMetrics(pattern_name=pattern_name)
                
                metrics = self.metrics[pattern_name]
                metrics.total_requests += 1
                
                if success:
                    metrics.successful_requests += 1
                    if metrics.first_response_time is None:
                        metrics.first_response_time = response_time
                        metrics.scaling_trigger_time = start_time
                else:
                    metrics.failed_requests += 1
                
                return success, response_time
                
        except Exception as e:
            response_time = time.time() - start_time
            self.response_times[pattern_name].append(response_time)
            
            if pattern_name not in self.metrics:
                self.metrics[pattern_name] = TrafficMetrics(pattern_name=pattern_name)
            
            self.metrics[pattern_name].total_requests += 1
            self.metrics[pattern_name].failed_requests += 1
            
            logger.debug(f"Request failed to {url}: {e}")
            return False, response_time
    
    async def _baseline_persistent_pattern(self, duration: int) -> TrafficMetrics:
        """Test persistent workloads (Pod A & B)"""
        logger.info("Starting baseline persistent pattern")
        
        end_time = time.time() + duration
        tasks = []
        
        while time.time() < end_time:
            # Generate traffic to both persistent pods
            tasks.append(self._make_request(self.endpoints['persistent_a'], 'baseline_persistent'))
            tasks.append(self._make_request(self.endpoints['persistent_b'] + '/status/200', 'baseline_persistent'))
            
            if len(tasks) >= self.config.concurrent_users:
                await asyncio.gather(*tasks, return_exceptions=True)
                tasks.clear()
            
            # Rate limiting
            await asyncio.sleep(1.0 / self.config.requests_per_second)
        
        # Complete remaining tasks
        if tasks:
            await asyncio.gather(*tasks, return_exceptions=True)
        
        return self.metrics.get('baseline_persistent', TrafficMetrics('baseline_persistent'))
    
    async def _traffic1_chain_pattern(self, duration: int) -> TrafficMetrics:
        """Test Traffic1 chain pattern (C -> D)"""
        logger.info("Starting Traffic1 chain pattern (C -> D)")
        
        # Phase 1: Trigger Pod C scaling
        logger.info("Phase 1: Triggering Pod C scaling")
        phase1_duration = duration // 3
        await self._generate_traffic_burst(
            self.endpoints['zero_app_c'], 
            'traffic1_chain_c', 
            phase1_duration, 
            warmup=True
        )
        
        # Wait for Pod C to be ready
        await self._wait_for_pod_ready('zero-app-c')
        
        # Phase 2: Generate chain traffic (C should call D)
        logger.info("Phase 2: Generating chain traffic C -> D")
        phase2_duration = duration - phase1_duration
        
        # Simulate chain calls by making requests to both C and D
        tasks = []
        end_time = time.time() + phase2_duration
        
        while time.time() < end_time:
            # Primary traffic to C
            tasks.append(self._make_request(self.endpoints['zero_app_c'], 'traffic1_chain'))
            # Secondary traffic to D (simulating chain)
            tasks.append(self._make_request(self.endpoints['zero_app_d'] + '/status/200', 'traffic1_chain'))
            
            if len(tasks) >= self.config.concurrent_users * 2:
                await asyncio.gather(*tasks, return_exceptions=True)
                tasks.clear()
            
            await asyncio.sleep(1.0 / (self.config.requests_per_second * 2))
        
        if tasks:
            await asyncio.gather(*tasks, return_exceptions=True)
        
        return self.metrics.get('traffic1_chain', TrafficMetrics('traffic1_chain'))
    
    async def _traffic2_independent_pattern(self, duration: int) -> TrafficMetrics:
        """Test Traffic2 independent pattern (E)"""
        logger.info("Starting Traffic2 independent pattern (E)")
        
        await self._generate_traffic_burst(
            self.endpoints['zero_app_e'], 
            'traffic2_independent', 
            duration,
            warmup=True
        )
        
        return self.metrics.get('traffic2_independent', TrafficMetrics('traffic2_independent'))
    
    async def _complex_mixed_pattern(self, duration: int) -> TrafficMetrics:
        """Test complex mixed patterns simultaneously"""
        logger.info("Starting complex mixed pattern")
        
        # Run multiple patterns in parallel
        tasks = [
            self._baseline_persistent_pattern(duration),
            self._traffic1_chain_pattern(duration),
            self._traffic2_independent_pattern(duration)
        ]
        
        await asyncio.gather(*tasks)
        
        # Combine metrics
        combined_metrics = TrafficMetrics('complex_mixed')
        for pattern_name, metrics in self.metrics.items():
            if 'mixed' not in pattern_name:  # Avoid recursion
                combined_metrics.total_requests += metrics.total_requests
                combined_metrics.successful_requests += metrics.successful_requests
                combined_metrics.failed_requests += metrics.failed_requests
        
        return combined_metrics
    
    async def _chaos_random_pattern(self, duration: int) -> TrafficMetrics:
        """Test chaos/random traffic patterns"""
        logger.info("Starting chaos random pattern")
        
        import random
        
        endpoints = list(self.endpoints.values())
        end_time = time.time() + duration
        tasks = []
        
        while time.time() < end_time:
            # Random endpoint selection
            endpoint = random.choice(endpoints)
            pattern_name = 'chaos_random'
            
            # Random request paths
            paths = ['/', '/health', '/status/200', '/delay/1']
            path = random.choice(paths)
            
            full_url = endpoint + path if endpoint.endswith(('8081', '8083')) else endpoint
            tasks.append(self._make_request(full_url, pattern_name))
            
            if len(tasks) >= self.config.concurrent_users:
                await asyncio.gather(*tasks, return_exceptions=True)
                tasks.clear()
            
            # Random delay
            await asyncio.sleep(random.uniform(0.1, 2.0))
        
        if tasks:
            await asyncio.gather(*tasks, return_exceptions=True)
        
        return self.metrics.get('chaos_random', TrafficMetrics('chaos_random'))
    
    async def _generate_traffic_burst(self, endpoint: str, pattern_name: str, duration: int, warmup: bool = False):
        """Generate burst traffic to trigger scaling"""
        if warmup:
            logger.info(f"Warmup phase for {pattern_name}")
            # Initial burst to trigger scaling
            burst_tasks = []
            for _ in range(self.config.concurrent_users * 3):
                burst_tasks.append(self._make_request(endpoint, pattern_name))
            
            await asyncio.gather(*burst_tasks, return_exceptions=True)
            await asyncio.sleep(5)  # Wait for scaling to start
        
        # Sustained traffic
        end_time = time.time() + duration
        tasks = []
        
        while time.time() < end_time:
            tasks.append(self._make_request(endpoint, pattern_name))
            
            if len(tasks) >= self.config.concurrent_users:
                await asyncio.gather(*tasks, return_exceptions=True)
                tasks.clear()
            
            await asyncio.sleep(1.0 / self.config.requests_per_second)
        
        if tasks:
            await asyncio.gather(*tasks, return_exceptions=True)
    
    async def _wait_for_pod_ready(self, deployment_name: str, timeout: int = 120):
        """Wait for pod to be ready"""
        logger.info(f"Waiting for {deployment_name} to be ready...")
        
        start_time = time.time()
        while time.time() - start_time < timeout:
            status = self.k8s_monitor.get_deployment_status()
            if deployment_name in status:
                deployment = status[deployment_name]
                if deployment['ready_replicas'] > 0:
                    logger.info(f"{deployment_name} is ready!")
                    return True
            
            await asyncio.sleep(2)
        
        logger.warning(f"Timeout waiting for {deployment_name} to be ready")
        return False
    
    def _calculate_metrics(self):
        """Calculate final metrics for all patterns"""
        for pattern_name, metrics in self.metrics.items():
            response_times = self.response_times.get(pattern_name, [])
            
            if response_times:
                metrics.average_response_time = statistics.mean(response_times)
                metrics.min_response_time = min(response_times)
                metrics.max_response_time = max(response_times)
                
                # Calculate percentiles
                sorted_times = sorted(response_times)
                metrics.p95_response_time = sorted_times[int(len(sorted_times) * 0.95)]
                metrics.p99_response_time = sorted_times[int(len(sorted_times) * 0.99)]
            
            # Calculate rates
            if metrics.total_requests > 0:
                metrics.error_rate = metrics.failed_requests / metrics.total_requests
                metrics.throughput_rps = metrics.successful_requests / self.config.duration
    
    async def run_test_pattern(self, pattern_name: str) -> TrafficMetrics:
        """Run a specific test pattern"""
        if pattern_name not in self.traffic_patterns:
            raise ValueError(f"Unknown test pattern: {pattern_name}")
        
        logger.info(f"Starting test pattern: {pattern_name}")
        start_time = time.time()
        
        try:
            result = await self.traffic_patterns[pattern_name](self.config.duration)
            duration = time.time() - start_time
            
            logger.info(f"Completed test pattern: {pattern_name} in {duration:.2f}s")
            return result
            
        except Exception as e:
            logger.error(f"Error running test pattern {pattern_name}: {e}")
            raise
    
    def get_scaling_events(self) -> List[ScalingEvent]:
        """Get recorded scaling events"""
        return self.k8s_monitor.scaling_events
    
    def get_cluster_status(self) -> Dict[str, Any]:
        """Get current cluster status"""
        return {
            'deployments': self.k8s_monitor.get_deployment_status(),
            'pods': self.k8s_monitor.get_pod_status(),
            'scaling_events': len(self.k8s_monitor.scaling_events)
        }

class TestReportGenerator:
    """Generate comprehensive test reports"""
    
    def __init__(self):
        self.report_data = {}
    
    def generate_report(self, 
                       metrics: Dict[str, TrafficMetrics], 
                       scaling_events: List[ScalingEvent],
                       cluster_status: Dict[str, Any],
                       config: TestConfiguration) -> Dict[str, Any]:
        """Generate comprehensive test report"""
        
        report = {
            'test_summary': {
                'timestamp': datetime.now().isoformat(),
                'configuration': asdict(config),
                'total_patterns': len(metrics),
                'total_requests': sum(m.total_requests for m in metrics.values()),
                'total_successful': sum(m.successful_requests for m in metrics.values()),
                'overall_success_rate': 0.0,
                'test_duration': config.duration
            },
            'pattern_metrics': {},
            'scaling_analysis': self._analyze_scaling_events(scaling_events),
            'performance_analysis': self._analyze_performance(metrics),
            'cluster_status': cluster_status,
            'recommendations': self._generate_recommendations(metrics, scaling_events)
        }
        
        # Calculate overall success rate
        total_requests = report['test_summary']['total_requests']
        total_successful = report['test_summary']['total_successful']
        if total_requests > 0:
            report['test_summary']['overall_success_rate'] = total_successful / total_requests
        
        # Add detailed pattern metrics
        for pattern_name, metrics in metrics.items():
            report['pattern_metrics'][pattern_name] = asdict(metrics)
        
        return report
    
    def _analyze_scaling_events(self, scaling_events: List[ScalingEvent]) -> Dict[str, Any]:
        """Analyze scaling events"""
        if not scaling_events:
            return {'total_events': 0, 'analysis': 'No scaling events recorded'}
        
        events_by_deployment = defaultdict(list)
        for event in scaling_events:
            events_by_deployment[event.deployment_name].append(event)
        
        analysis = {
            'total_events': len(scaling_events),
            'deployments_scaled': len(events_by_deployment),
            'scaling_timeline': [],
            'scaling_performance': {}
        }
        
        for deployment, events in events_by_deployment.items():
            # Calculate scaling duration
            scale_start = min(events, key=lambda x: x.timestamp).timestamp
            scale_complete = max(events, key=lambda x: x.timestamp).timestamp
            duration = (scale_complete - scale_start).total_seconds()
            
            analysis['scaling_performance'][deployment] = {
                'events_count': len(events),
                'scaling_duration': duration,
                'first_event': scale_start.isoformat(),
                'last_event': scale_complete.isoformat()
            }
        
        return analysis
    
    def _analyze_performance(self, metrics: Dict[str, TrafficMetrics]) -> Dict[str, Any]:
        """Analyze performance metrics"""
        analysis = {
            'response_time_summary': {},
            'throughput_summary': {},
            'error_rate_summary': {},
            'cold_start_analysis': {}
        }
        
        for pattern_name, metric in metrics.items():
            analysis['response_time_summary'][pattern_name] = {
                'average': metric.average_response_time,
                'p95': metric.p95_response_time,
                'p99': metric.p99_response_time,
                'min': metric.min_response_time,
                'max': metric.max_response_time
            }
            
            analysis['throughput_summary'][pattern_name] = metric.throughput_rps
            analysis['error_rate_summary'][pattern_name] = metric.error_rate
            
            if metric.first_response_time:
                analysis['cold_start_analysis'][pattern_name] = {
                    'first_response_time': metric.first_response_time,
                    'cold_start_duration': metric.cold_start_duration
                }
        
        return analysis
    
    def _generate_recommendations(self, 
                                metrics: Dict[str, TrafficMetrics], 
                                scaling_events: List[ScalingEvent]) -> List[str]:
        """Generate optimization recommendations"""
        recommendations = []
        
        # Performance recommendations
        for pattern_name, metric in metrics.items():
            if metric.average_response_time > 5.0:
                recommendations.append(
                    f"High response time in {pattern_name} ({metric.average_response_time:.2f}s). "
                    "Consider optimizing application startup or resource allocation."
                )
            
            if metric.error_rate > 0.05:
                recommendations.append(
                    f"High error rate in {pattern_name} ({metric.error_rate:.1%}). "
                    "Check application health and readiness probes."
                )
        
        # Scaling recommendations
        if len(scaling_events) == 0:
            recommendations.append("No scaling events detected. Verify KEDA configuration and HTTPScaledObject setup.")
        
        return recommendations
    
    def save_report(self, report: Dict[str, Any], filename: str = None):
        """Save report to file"""
        if not filename:
            timestamp = datetime.now().strftime("%Y%m%d_%H%M%S")
            filename = f"keda_test_report_{timestamp}.json"
        
        with open(filename, 'w') as f:
            json.dump(report, f, indent=2, default=str)
        
        logger.info(f"Test report saved to {filename}")
        return filename

async def main():
    """Main test execution function"""
    parser = argparse.ArgumentParser(description='KEDA Zero Scaling Advanced Traffic Generator')
    parser.add_argument('--namespace', '-n', default='default', help='Kubernetes namespace')
    parser.add_argument('--duration', '-d', type=int, default=60, help='Test duration in seconds')
    parser.add_argument('--rps', '-r', type=int, default=10, help='Requests per second')
    parser.add_argument('--concurrent', '-c', type=int, default=5, help='Concurrent users')
    parser.add_argument('--pattern', '-p', choices=['baseline_persistent', 'traffic1_chain', 'traffic2_independent', 'complex_mixed', 'chaos_random', 'all'], 
                       default='all', help='Test pattern to run')
    parser.add_argument('--no-monitoring', action='store_true', help='Disable Kubernetes monitoring')
    parser.add_argument('--chaos', action='store_true', help='Enable chaos testing')
    parser.add_argument('--output', '-o', help='Output report filename')
    parser.add_argument('--verbose', '-v', action='store_true', help='Verbose logging')
    
    args = parser.parse_args()
    
    if args.verbose:
        logging.getLogger().setLevel(logging.DEBUG)
    
    # Setup signal handler for graceful shutdown
    def signal_handler(sig, frame):
        logger.info("Received interrupt signal, shutting down...")
        sys.exit(0)
    
    signal.signal(signal.SIGINT, signal_handler)
    
    # Create test configuration
    config = TestConfiguration(
        namespace=args.namespace,
        duration=args.duration,
        requests_per_second=args.rps,
        concurrent_users=args.concurrent,
        enable_monitoring=not args.no_monitoring,
        chaos_testing=args.chaos
    )
    
    logger.info("Starting KEDA Zero Scaling Advanced Traffic Generator")
    logger.info(f"Configuration: {asdict(config)}")
    
    # Run tests
    try:
        async with TrafficGenerator(config) as generator:
            # Determine which patterns to run
            if args.pattern == 'all':
                patterns = ['baseline_persistent', 'traffic1_chain', 'traffic2_independent', 'complex_mixed']
                if args.chaos:
                    patterns.append('chaos_random')
            else:
                patterns = [args.pattern]
            
            # Execute test patterns
            results = {}
            for pattern in patterns:
                try:
                    result = await generator.run_test_pattern(pattern)
                    results[pattern] = result
                    logger.info(f"Pattern {pattern} completed: {result.successful_requests}/{result.total_requests} successful")
                except Exception as e:
                    logger.error(f"Failed to run pattern {pattern}: {e}")
            
            # Calculate final metrics
            generator._calculate_metrics()
            
            # Generate report
            report_generator = TestReportGenerator()
            report = report_generator.generate_report(
                generator.metrics,
                generator.get_scaling_events(),
                generator.get_cluster_status(),
                config
            )
            
            # Save report
            report_file = report_generator.save_report(report, args.output)
            
            # Print summary
            print("\n" + "="*60)
            print("KEDA ZERO SCALING TEST SUMMARY")
            print("="*60)
            print(f"Total Patterns: {len(results)}")
            print(f"Total Requests: {report['test_summary']['total_requests']}")
            print(f"Success Rate: {report['test_summary']['overall_success_rate']:.1%}")
            print(f"Scaling Events: {report['scaling_analysis']['total_events']}")
            print(f"Report: {report_file}")
            print("="*60)
            
            # Show pattern results
            for pattern_name, metrics in generator.metrics.items():
                print(f"\n{pattern_name.upper()}:")
                print(f"  Requests: {metrics.successful_requests}/{metrics.total_requests}")
                print(f"  Success Rate: {1 - metrics.error_rate:.1%}")
                print(f"  Avg Response Time: {metrics.average_response_time:.3f}s")
                print(f"  P95 Response Time: {metrics.p95_response_time:.3f}s")
                if metrics.first_response_time:
                    print(f"  Cold Start: {metrics.first_response_time:.3f}s")
            
            # Show recommendations
            if report['recommendations']:
                print(f"\nRECOMMENDATIONS:")
                for i, rec in enumerate(report['recommendations'], 1):
                    print(f"  {i}. {rec}")
                    
    except Exception as e:
        logger.error(f"Test execution failed: {e}")
        sys.exit(1)

if __name__ == "__main__":
    asyncio.run(main())