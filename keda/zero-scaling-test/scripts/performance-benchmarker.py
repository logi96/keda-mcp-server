#!/usr/bin/env python3
"""
KEDA Performance Benchmarker
============================

Advanced performance benchmarking tool for KEDA zero scaling scenarios.
Provides detailed performance analysis, load testing capabilities, and
comprehensive benchmarking reports for scaling behavior validation.

Features:
- Configurable load testing patterns
- Performance regression detection
- Scaling latency measurement
- Throughput analysis under various loads
- Resource utilization correlation
- Comparative benchmark reporting
- Performance threshold validation
- Stress testing capabilities
"""

import asyncio
import aiohttp
import time
import json
import argparse
import logging
import statistics
import psutil
import threading
from datetime import datetime, timedelta
from dataclasses import dataclass, asdict, field
from typing import Dict, List, Optional, Tuple, Any, Callable
from concurrent.futures import ThreadPoolExecutor, as_completed
from collections import defaultdict, deque
import numpy as np
import kubernetes
from kubernetes import client, config
import signal
import sys
import csv

# Configure logging
logging.basicConfig(
    level=logging.INFO,
    format='%(asctime)s - %(name)s - %(levelname)s - %(message)s'
)
logger = logging.getLogger(__name__)

@dataclass
class LoadPattern:
    """Load testing pattern configuration"""
    name: str
    duration: int
    ramp_up_time: int
    steady_state_time: int
    ramp_down_time: int
    min_rps: int
    max_rps: int
    concurrent_users: int
    target_endpoints: List[str]
    pattern_type: str  # 'linear', 'step', 'spike', 'sine_wave', 'random'

@dataclass
class PerformanceMetrics:
    """Comprehensive performance metrics"""
    test_name: str
    timestamp: datetime
    
    # Response time metrics
    avg_response_time: float = 0.0
    p50_response_time: float = 0.0
    p95_response_time: float = 0.0
    p99_response_time: float = 0.0
    p999_response_time: float = 0.0
    min_response_time: float = float('inf')
    max_response_time: float = 0.0
    
    # Throughput metrics
    requests_per_second: float = 0.0
    successful_requests: int = 0
    failed_requests: int = 0
    total_requests: int = 0
    success_rate: float = 0.0
    
    # Scaling metrics
    initial_replicas: int = 0
    max_replicas_reached: int = 0
    time_to_first_scale: float = 0.0
    time_to_max_scale: float = 0.0
    scaling_stability_time: float = 0.0
    scale_down_time: float = 0.0
    
    # Resource metrics
    avg_cpu_usage: float = 0.0
    avg_memory_usage: float = 0.0
    max_cpu_usage: float = 0.0
    max_memory_usage: float = 0.0
    
    # Error analysis
    error_distribution: Dict[str, int] = field(default_factory=dict)
    timeout_count: int = 0
    connection_errors: int = 0
    
    # Cold start metrics
    cold_start_count: int = 0
    avg_cold_start_time: float = 0.0
    p95_cold_start_time: float = 0.0

@dataclass
class BenchmarkResult:
    """Complete benchmark result"""
    benchmark_id: str
    start_time: datetime
    end_time: datetime
    configuration: Dict[str, Any]
    load_patterns: List[LoadPattern]
    performance_metrics: List[PerformanceMetrics]
    scaling_events: List[Dict[str, Any]]
    resource_utilization: List[Dict[str, Any]]
    summary: Dict[str, Any]
    recommendations: List[str]

class ResourceMonitor:
    """System resource monitoring"""
    
    def __init__(self, namespace: str, interval: float = 1.0):
        self.namespace = namespace
        self.interval = interval
        self.monitoring = False
        self.resource_data: List[Dict[str, Any]] = []
        self.monitor_thread = None
        
        # Initialize Kubernetes client
        try:
            config.load_incluster_config()
        except:
            config.load_kube_config()
        
        self.v1 = client.CoreV1Api()
        self.custom_api = client.CustomObjectsApi()
    
    def start_monitoring(self):
        """Start resource monitoring"""
        self.monitoring = True
        self.monitor_thread = threading.Thread(target=self._monitor_resources)
        self.monitor_thread.daemon = True
        self.monitor_thread.start()
        logger.info("Started resource monitoring")
    
    def stop_monitoring(self):
        """Stop resource monitoring"""
        self.monitoring = False
        if self.monitor_thread:
            self.monitor_thread.join(timeout=5)
        logger.info("Stopped resource monitoring")
    
    def _monitor_resources(self):
        """Monitor system and pod resources"""
        while self.monitoring:
            try:
                timestamp = datetime.now()
                
                # System resources
                system_metrics = {
                    'timestamp': timestamp,
                    'system_cpu': psutil.cpu_percent(),
                    'system_memory': psutil.virtual_memory().percent,
                    'system_disk': psutil.disk_usage('/').percent
                }
                
                # Kubernetes pod metrics
                try:
                    # Get pod metrics (requires metrics-server)
                    pod_metrics = self.custom_api.list_namespaced_custom_object(
                        group="metrics.k8s.io",
                        version="v1beta1",
                        namespace=self.namespace,
                        plural="pods"
                    )
                    
                    pod_resource_data = {}
                    for pod_metric in pod_metrics.get('items', []):
                        pod_name = pod_metric['metadata']['name']
                        
                        # Extract CPU and memory usage
                        for container in pod_metric['containers']:
                            cpu_usage = self._parse_quantity(container['usage']['cpu'])
                            memory_usage = self._parse_quantity(container['usage']['memory'])
                            
                            pod_resource_data[pod_name] = {
                                'cpu_usage': cpu_usage,
                                'memory_usage': memory_usage
                            }
                    
                    system_metrics['pod_metrics'] = pod_resource_data
                    
                except Exception as e:
                    logger.debug(f"Could not fetch pod metrics: {e}")
                    system_metrics['pod_metrics'] = {}
                
                self.resource_data.append(system_metrics)
                
                # Keep only last 1000 data points
                if len(self.resource_data) > 1000:
                    self.resource_data = self.resource_data[-1000:]
                
                time.sleep(self.interval)
                
            except Exception as e:
                logger.error(f"Error monitoring resources: {e}")
                time.sleep(self.interval)
    
    def _parse_quantity(self, quantity_str: str) -> float:
        """Parse Kubernetes quantity string to float"""
        try:
            # Simple parsing - extend for more comprehensive support
            if quantity_str.endswith('n'):
                return float(quantity_str[:-1]) / 1e9
            elif quantity_str.endswith('u'):
                return float(quantity_str[:-1]) / 1e6
            elif quantity_str.endswith('m'):
                return float(quantity_str[:-1]) / 1e3
            elif quantity_str.endswith('Ki'):
                return float(quantity_str[:-2]) * 1024
            elif quantity_str.endswith('Mi'):
                return float(quantity_str[:-2]) * 1024 * 1024
            elif quantity_str.endswith('Gi'):
                return float(quantity_str[:-2]) * 1024 * 1024 * 1024
            else:
                return float(quantity_str)
        except:
            return 0.0
    
    def get_average_metrics(self, start_time: datetime, end_time: datetime) -> Dict[str, float]:
        """Get average resource metrics for time period"""
        relevant_data = [
            data for data in self.resource_data
            if start_time <= data['timestamp'] <= end_time
        ]
        
        if not relevant_data:
            return {}
        
        # Calculate averages
        avg_system_cpu = statistics.mean([d['system_cpu'] for d in relevant_data])
        avg_system_memory = statistics.mean([d['system_memory'] for d in relevant_data])
        
        # Calculate pod averages
        all_pod_cpu = []
        all_pod_memory = []
        
        for data in relevant_data:
            for pod_metrics in data['pod_metrics'].values():
                all_pod_cpu.append(pod_metrics['cpu_usage'])
                all_pod_memory.append(pod_metrics['memory_usage'])
        
        return {
            'avg_system_cpu': avg_system_cpu,
            'avg_system_memory': avg_system_memory,
            'avg_pod_cpu': statistics.mean(all_pod_cpu) if all_pod_cpu else 0,
            'avg_pod_memory': statistics.mean(all_pod_memory) if all_pod_memory else 0,
            'max_system_cpu': max([d['system_cpu'] for d in relevant_data]),
            'max_system_memory': max([d['system_memory'] for d in relevant_data]),
            'max_pod_cpu': max(all_pod_cpu) if all_pod_cpu else 0,
            'max_pod_memory': max(all_pod_memory) if all_pod_memory else 0
        }

class LoadGenerator:
    """Advanced load generation with various patterns"""
    
    def __init__(self, endpoints: Dict[str, str], timeout: float = 30.0):
        self.endpoints = endpoints
        self.timeout = timeout
        self.session: Optional[aiohttp.ClientSession] = None
        self.response_times: List[float] = []
        self.request_results: List[Dict[str, Any]] = []
        self.scaling_events: List[Dict[str, Any]] = []
        
    async def __aenter__(self):
        """Async context manager entry"""
        timeout = aiohttp.ClientTimeout(total=self.timeout)
        self.session = aiohttp.ClientSession(timeout=timeout)
        return self
    
    async def __aexit__(self, exc_type, exc_val, exc_tb):
        """Async context manager exit"""
        if self.session:
            await self.session.close()
    
    async def execute_load_pattern(self, pattern: LoadPattern) -> PerformanceMetrics:
        """Execute a specific load pattern"""
        logger.info(f"Executing load pattern: {pattern.name}")
        
        start_time = datetime.now()
        pattern_start_time = time.time()
        
        # Initialize metrics
        metrics = PerformanceMetrics(
            test_name=pattern.name,
            timestamp=start_time
        )
        
        # Reset data collectors
        self.response_times.clear()
        self.request_results.clear()
        
        # Generate load based on pattern type
        if pattern.pattern_type == 'linear':
            await self._linear_load_pattern(pattern)
        elif pattern.pattern_type == 'step':
            await self._step_load_pattern(pattern)
        elif pattern.pattern_type == 'spike':
            await self._spike_load_pattern(pattern)
        elif pattern.pattern_type == 'sine_wave':
            await self._sine_wave_load_pattern(pattern)
        elif pattern.pattern_type == 'random':
            await self._random_load_pattern(pattern)
        else:
            logger.warning(f"Unknown pattern type: {pattern.pattern_type}, using linear")
            await self._linear_load_pattern(pattern)
        
        # Calculate metrics
        end_time = datetime.now()
        total_duration = time.time() - pattern_start_time
        
        metrics = self._calculate_metrics(metrics, total_duration)
        
        logger.info(f"Load pattern {pattern.name} completed: "
                   f"{metrics.successful_requests}/{metrics.total_requests} successful, "
                   f"avg response: {metrics.avg_response_time:.3f}s")
        
        return metrics
    
    async def _linear_load_pattern(self, pattern: LoadPattern):
        """Linear ramp-up load pattern"""
        total_time = pattern.duration
        
        # Ramp up phase
        await self._ramp_load(
            pattern.min_rps, pattern.max_rps, 
            pattern.ramp_up_time, pattern.concurrent_users, 
            pattern.target_endpoints
        )
        
        # Steady state phase
        await self._steady_load(
            pattern.max_rps, pattern.steady_state_time, 
            pattern.concurrent_users, pattern.target_endpoints
        )
        
        # Ramp down phase
        await self._ramp_load(
            pattern.max_rps, pattern.min_rps, 
            pattern.ramp_down_time, pattern.concurrent_users, 
            pattern.target_endpoints
        )
    
    async def _step_load_pattern(self, pattern: LoadPattern):
        """Step load pattern with discrete load levels"""
        steps = 5
        step_duration = pattern.duration // steps
        step_size = (pattern.max_rps - pattern.min_rps) // steps
        
        current_rps = pattern.min_rps
        
        for step in range(steps):
            logger.info(f"Step {step + 1}/{steps}: {current_rps} RPS")
            await self._steady_load(
                current_rps, step_duration,
                pattern.concurrent_users, pattern.target_endpoints
            )
            current_rps += step_size
    
    async def _spike_load_pattern(self, pattern: LoadPattern):
        """Spike load pattern with sudden load increases"""
        base_duration = pattern.duration // 4
        spike_duration = pattern.duration // 8
        
        # Base load
        await self._steady_load(
            pattern.min_rps, base_duration,
            pattern.concurrent_users, pattern.target_endpoints
        )
        
        # Spike
        logger.info(f"Load spike: {pattern.max_rps} RPS")
        await self._steady_load(
            pattern.max_rps, spike_duration,
            pattern.concurrent_users * 2, pattern.target_endpoints
        )
        
        # Back to base
        await self._steady_load(
            pattern.min_rps, base_duration,
            pattern.concurrent_users, pattern.target_endpoints
        )
        
        # Another spike
        await self._steady_load(
            pattern.max_rps, spike_duration,
            pattern.concurrent_users * 2, pattern.target_endpoints
        )
        
        # Final base
        await self._steady_load(
            pattern.min_rps, base_duration,
            pattern.concurrent_users, pattern.target_endpoints
        )
    
    async def _sine_wave_load_pattern(self, pattern: LoadPattern):
        """Sine wave load pattern"""
        duration = pattern.duration
        interval = 2.0  # Check every 2 seconds
        steps = int(duration / interval)
        
        for i in range(steps):
            # Calculate sine wave position
            progress = i / steps  # 0 to 1
            sine_value = (np.sin(progress * 4 * np.pi) + 1) / 2  # 0 to 1
            
            current_rps = int(pattern.min_rps + 
                            (pattern.max_rps - pattern.min_rps) * sine_value)
            
            await self._steady_load(
                current_rps, interval,
                pattern.concurrent_users, pattern.target_endpoints
            )
    
    async def _random_load_pattern(self, pattern: LoadPattern):
        """Random load pattern"""
        import random
        
        duration = pattern.duration
        interval = 5.0  # Change load every 5 seconds
        steps = int(duration / interval)
        
        for i in range(steps):
            current_rps = random.randint(pattern.min_rps, pattern.max_rps)
            await self._steady_load(
                current_rps, interval,
                pattern.concurrent_users, pattern.target_endpoints
            )
    
    async def _ramp_load(self, start_rps: int, end_rps: int, duration: int, 
                        concurrent: int, endpoints: List[str]):
        """Ramp load from start_rps to end_rps over duration"""
        if duration <= 0:
            return
            
        steps = duration
        rps_increment = (end_rps - start_rps) / steps
        
        for i in range(steps):
            current_rps = int(start_rps + (rps_increment * i))
            await self._steady_load(current_rps, 1, concurrent, endpoints)
    
    async def _steady_load(self, rps: int, duration: int, concurrent: int, endpoints: List[str]):
        """Generate steady load at specified RPS"""
        if rps <= 0 or duration <= 0:
            return
        
        end_time = time.time() + duration
        request_interval = 1.0 / rps if rps > 0 else 1.0
        
        tasks = []
        
        while time.time() < end_time:
            # Select endpoint
            endpoint_key = np.random.choice(endpoints) if endpoints else 'zero_app_c'
            endpoint_url = self.endpoints.get(endpoint_key, 'http://localhost:8080')
            
            # Create request task
            task = self._make_request(endpoint_url, endpoint_key)
            tasks.append(task)
            
            # Manage concurrency
            if len(tasks) >= concurrent:
                # Wait for some tasks to complete
                completed_tasks = await asyncio.gather(*tasks[:concurrent//2], return_exceptions=True)
                tasks = tasks[concurrent//2:]
            
            # Rate limiting
            await asyncio.sleep(request_interval)
        
        # Complete remaining tasks
        if tasks:
            await asyncio.gather(*tasks, return_exceptions=True)
    
    async def _make_request(self, url: str, endpoint_name: str) -> Dict[str, Any]:
        """Make HTTP request and record metrics"""
        start_time = time.time()
        result = {
            'timestamp': datetime.now(),
            'endpoint': endpoint_name,
            'url': url,
            'success': False,
            'response_time': 0.0,
            'status_code': 0,
            'error': None,
            'is_cold_start': False
        }
        
        try:
            async with self.session.get(url) as response:
                response_time = time.time() - start_time
                result.update({
                    'success': 200 <= response.status < 400,
                    'response_time': response_time,
                    'status_code': response.status,
                    'is_cold_start': response_time > 5.0  # Simple cold start detection
                })
                
        except asyncio.TimeoutError:
            result.update({
                'response_time': time.time() - start_time,
                'error': 'timeout'
            })
        except Exception as e:
            result.update({
                'response_time': time.time() - start_time,
                'error': str(type(e).__name__)
            })
        
        self.response_times.append(result['response_time'])
        self.request_results.append(result)
        
        return result
    
    def _calculate_metrics(self, metrics: PerformanceMetrics, duration: float) -> PerformanceMetrics:
        """Calculate performance metrics from collected data"""
        if not self.request_results:
            return metrics
        
        successful_results = [r for r in self.request_results if r['success']]
        failed_results = [r for r in self.request_results if not r['success']]
        cold_starts = [r for r in self.request_results if r.get('is_cold_start', False)]
        
        # Basic counts
        metrics.total_requests = len(self.request_results)
        metrics.successful_requests = len(successful_results)
        metrics.failed_requests = len(failed_results)
        metrics.success_rate = metrics.successful_requests / metrics.total_requests if metrics.total_requests > 0 else 0
        
        # Response time metrics
        if self.response_times:
            sorted_times = sorted(self.response_times)
            metrics.avg_response_time = statistics.mean(self.response_times)
            metrics.min_response_time = min(self.response_times)
            metrics.max_response_time = max(self.response_times)
            
            # Percentiles
            metrics.p50_response_time = sorted_times[int(len(sorted_times) * 0.5)]
            metrics.p95_response_time = sorted_times[int(len(sorted_times) * 0.95)]
            metrics.p99_response_time = sorted_times[int(len(sorted_times) * 0.99)]
            if len(sorted_times) > 1000:
                metrics.p999_response_time = sorted_times[int(len(sorted_times) * 0.999)]
        
        # Throughput
        metrics.requests_per_second = metrics.successful_requests / duration if duration > 0 else 0
        
        # Error analysis
        error_counts = defaultdict(int)
        for result in failed_results:
            error_type = result.get('error', 'unknown')
            error_counts[error_type] += 1
        
        metrics.error_distribution = dict(error_counts)
        metrics.timeout_count = error_counts.get('timeout', 0)
        metrics.connection_errors = error_counts.get('ClientConnectorError', 0)
        
        # Cold start metrics
        if cold_starts:
            cold_start_times = [r['response_time'] for r in cold_starts]
            metrics.cold_start_count = len(cold_starts)
            metrics.avg_cold_start_time = statistics.mean(cold_start_times)
            metrics.p95_cold_start_time = sorted(cold_start_times)[int(len(cold_start_times) * 0.95)]
        
        return metrics

class KedaPerformanceBenchmarker:
    """Main KEDA performance benchmarker"""
    
    def __init__(self, namespace: str = "default"):
        self.namespace = namespace
        self.resource_monitor = ResourceMonitor(namespace)
        
        # Service endpoints
        self.endpoints = {
            'persistent_a': f'http://persistent-app-a-service.{namespace}.svc.cluster.local:8080',
            'persistent_b': f'http://persistent-app-b-service.{namespace}.svc.cluster.local:8081',
            'zero_app_c': f'http://zero-app-c-service.{namespace}.svc.cluster.local:8082',
            'zero_app_d': f'http://zero-app-d-service.{namespace}.svc.cluster.local:8083',
            'zero_app_e': f'http://zero-app-e-service.{namespace}.svc.cluster.local:8084'
        }
        
        # Predefined load patterns
        self.load_patterns = {
            'baseline': LoadPattern(
                name='baseline_load',
                duration=60,
                ramp_up_time=10,
                steady_state_time=40,
                ramp_down_time=10,
                min_rps=1,
                max_rps=10,
                concurrent_users=5,
                target_endpoints=['persistent_a', 'persistent_b'],
                pattern_type='linear'
            ),
            'zero_scaling': LoadPattern(
                name='zero_scaling_test',
                duration=120,
                ramp_up_time=20,
                steady_state_time=80,
                ramp_down_time=20,
                min_rps=0,
                max_rps=50,
                concurrent_users=10,
                target_endpoints=['zero_app_c', 'zero_app_d', 'zero_app_e'],
                pattern_type='linear'
            ),
            'stress_test': LoadPattern(
                name='stress_test',
                duration=300,
                ramp_up_time=60,
                steady_state_time=180,
                ramp_down_time=60,
                min_rps=10,
                max_rps=200,
                concurrent_users=50,
                target_endpoints=['zero_app_c', 'zero_app_d', 'zero_app_e'],
                pattern_type='linear'
            ),
            'spike_test': LoadPattern(
                name='spike_test',
                duration=180,
                ramp_up_time=0,
                steady_state_time=0,
                ramp_down_time=0,
                min_rps=5,
                max_rps=100,
                concurrent_users=20,
                target_endpoints=['zero_app_c'],
                pattern_type='spike'
            ),
            'wave_test': LoadPattern(
                name='wave_test',
                duration=240,
                ramp_up_time=0,
                steady_state_time=0,
                ramp_down_time=0,
                min_rps=5,
                max_rps=80,
                concurrent_users=15,
                target_endpoints=['zero_app_e'],
                pattern_type='sine_wave'
            )
        }
    
    async def run_benchmark_suite(self, patterns: List[str] = None) -> BenchmarkResult:
        """Run complete benchmark suite"""
        if patterns is None:
            patterns = ['baseline', 'zero_scaling', 'spike_test']
        
        benchmark_id = f"keda_benchmark_{datetime.now().strftime('%Y%m%d_%H%M%S')}"
        start_time = datetime.now()
        
        logger.info(f"Starting benchmark suite: {benchmark_id}")
        logger.info(f"Running patterns: {patterns}")
        
        # Start resource monitoring
        self.resource_monitor.start_monitoring()
        
        try:
            results = []
            
            async with LoadGenerator(self.endpoints) as load_gen:
                for pattern_name in patterns:
                    if pattern_name not in self.load_patterns:
                        logger.warning(f"Unknown pattern: {pattern_name}, skipping")
                        continue
                    
                    pattern = self.load_patterns[pattern_name]
                    logger.info(f"Running benchmark pattern: {pattern_name}")
                    
                    # Run the load pattern
                    pattern_start = datetime.now()
                    metrics = await load_gen.execute_load_pattern(pattern)
                    pattern_end = datetime.now()
                    
                    # Get resource metrics for this pattern
                    resource_metrics = self.resource_monitor.get_average_metrics(pattern_start, pattern_end)
                    
                    # Update metrics with resource data
                    metrics.avg_cpu_usage = resource_metrics.get('avg_pod_cpu', 0)
                    metrics.avg_memory_usage = resource_metrics.get('avg_pod_memory', 0)
                    metrics.max_cpu_usage = resource_metrics.get('max_pod_cpu', 0)
                    metrics.max_memory_usage = resource_metrics.get('max_pod_memory', 0)
                    
                    results.append(metrics)
                    
                    logger.info(f"Completed pattern {pattern_name}: "
                              f"RPS: {metrics.requests_per_second:.1f}, "
                              f"Success: {metrics.success_rate:.1%}, "
                              f"P95: {metrics.p95_response_time:.3f}s")
                    
                    # Cool-down period between patterns
                    if pattern_name != patterns[-1]:
                        logger.info("Cool-down period...")
                        await asyncio.sleep(30)
            
        finally:
            self.resource_monitor.stop_monitoring()
        
        end_time = datetime.now()
        
        # Create benchmark result
        benchmark_result = BenchmarkResult(
            benchmark_id=benchmark_id,
            start_time=start_time,
            end_time=end_time,
            configuration={
                'namespace': self.namespace,
                'patterns_executed': patterns,
                'endpoints': self.endpoints
            },
            load_patterns=[self.load_patterns[p] for p in patterns if p in self.load_patterns],
            performance_metrics=results,
            scaling_events=[],  # TODO: Integrate with scaling monitor
            resource_utilization=self.resource_monitor.resource_data,
            summary=self._generate_summary(results),
            recommendations=self._generate_recommendations(results)
        )
        
        logger.info(f"Benchmark suite completed: {benchmark_id}")
        return benchmark_result
    
    def _generate_summary(self, metrics: List[PerformanceMetrics]) -> Dict[str, Any]:
        """Generate benchmark summary"""
        if not metrics:
            return {}
        
        total_requests = sum(m.total_requests for m in metrics)
        total_successful = sum(m.successful_requests for m in metrics)
        
        avg_response_times = [m.avg_response_time for m in metrics if m.avg_response_time > 0]
        p95_response_times = [m.p95_response_time for m in metrics if m.p95_response_time > 0]
        
        return {
            'total_patterns': len(metrics),
            'total_requests': total_requests,
            'total_successful': total_successful,
            'overall_success_rate': total_successful / total_requests if total_requests > 0 else 0,
            'avg_response_time': statistics.mean(avg_response_times) if avg_response_times else 0,
            'avg_p95_response_time': statistics.mean(p95_response_times) if p95_response_times else 0,
            'max_rps_achieved': max(m.requests_per_second for m in metrics),
            'total_cold_starts': sum(m.cold_start_count for m in metrics),
            'patterns_summary': {
                m.test_name: {
                    'requests': m.total_requests,
                    'success_rate': m.success_rate,
                    'avg_response_time': m.avg_response_time,
                    'p95_response_time': m.p95_response_time,
                    'rps': m.requests_per_second
                } for m in metrics
            }
        }
    
    def _generate_recommendations(self, metrics: List[PerformanceMetrics]) -> List[str]:
        """Generate performance recommendations"""
        recommendations = []
        
        for metric in metrics:
            # High response time
            if metric.avg_response_time > 2.0:
                recommendations.append(
                    f"{metric.test_name}: High average response time ({metric.avg_response_time:.2f}s). "
                    "Consider optimizing application startup or resource limits."
                )
            
            # High P95 response time
            if metric.p95_response_time > 5.0:
                recommendations.append(
                    f"{metric.test_name}: High P95 response time ({metric.p95_response_time:.2f}s). "
                    "Check for scaling delays or resource contention."
                )
            
            # Low success rate
            if metric.success_rate < 0.95:
                recommendations.append(
                    f"{metric.test_name}: Low success rate ({metric.success_rate:.1%}). "
                    "Review error distribution and scaling configuration."
                )
            
            # High cold start count
            if metric.cold_start_count > metric.total_requests * 0.1:
                recommendations.append(
                    f"{metric.test_name}: High cold start rate ({metric.cold_start_count}/{metric.total_requests}). "
                    "Consider adjusting scaling policies or warm-up strategies."
                )
            
            # Resource utilization
            if metric.max_cpu_usage > 0.8:
                recommendations.append(
                    f"{metric.test_name}: High CPU utilization ({metric.max_cpu_usage:.1%}). "
                    "Consider increasing CPU limits or replica count."
                )
        
        return recommendations
    
    def export_results(self, result: BenchmarkResult, filename: str = None) -> str:
        """Export benchmark results"""
        if not filename:
            filename = f"{result.benchmark_id}_results.json"
        
        # Convert dataclasses to dict for JSON serialization
        export_data = {
            'benchmark_id': result.benchmark_id,
            'start_time': result.start_time.isoformat(),
            'end_time': result.end_time.isoformat(),
            'configuration': result.configuration,
            'load_patterns': [asdict(pattern) for pattern in result.load_patterns],
            'performance_metrics': [asdict(metrics) for metrics in result.performance_metrics],
            'scaling_events': result.scaling_events,
            'summary': result.summary,
            'recommendations': result.recommendations
        }
        
        with open(filename, 'w') as f:
            json.dump(export_data, f, indent=2, default=str)
        
        logger.info(f"Benchmark results exported to {filename}")
        return filename
    
    def export_csv_summary(self, result: BenchmarkResult, filename: str = None) -> str:
        """Export summary as CSV for easy analysis"""
        if not filename:
            filename = f"{result.benchmark_id}_summary.csv"
        
        with open(filename, 'w', newline='') as csvfile:
            writer = csv.writer(csvfile)
            
            # Write header
            writer.writerow([
                'Pattern', 'Total_Requests', 'Successful_Requests', 'Success_Rate',
                'Avg_Response_Time', 'P95_Response_Time', 'P99_Response_Time',
                'RPS', 'Cold_Starts', 'Avg_Cold_Start_Time',
                'Max_CPU', 'Max_Memory', 'Error_Rate'
            ])
            
            # Write data
            for metrics in result.performance_metrics:
                writer.writerow([
                    metrics.test_name,
                    metrics.total_requests,
                    metrics.successful_requests,
                    f"{metrics.success_rate:.3f}",
                    f"{metrics.avg_response_time:.3f}",
                    f"{metrics.p95_response_time:.3f}",
                    f"{metrics.p99_response_time:.3f}",
                    f"{metrics.requests_per_second:.2f}",
                    metrics.cold_start_count,
                    f"{metrics.avg_cold_start_time:.3f}",
                    f"{metrics.max_cpu_usage:.3f}",
                    f"{metrics.max_memory_usage:.3f}",
                    f"{1 - metrics.success_rate:.3f}"
                ])
        
        logger.info(f"CSV summary exported to {filename}")
        return filename

async def main():
    """Main benchmarking function"""
    parser = argparse.ArgumentParser(description='KEDA Performance Benchmarker')
    parser.add_argument('--namespace', '-n', default='default', help='Kubernetes namespace')
    parser.add_argument('--patterns', '-p', nargs='+', 
                       choices=['baseline', 'zero_scaling', 'stress_test', 'spike_test', 'wave_test', 'all'],
                       default=['baseline', 'zero_scaling'], help='Benchmark patterns to run')
    parser.add_argument('--output-dir', default='.', help='Output directory')
    parser.add_argument('--custom-pattern', help='JSON file with custom load pattern')
    parser.add_argument('--verbose', '-v', action='store_true', help='Verbose logging')
    
    args = parser.parse_args()
    
    if args.verbose:
        logging.getLogger().setLevel(logging.DEBUG)
    
    # Handle 'all' pattern selection
    if 'all' in args.patterns:
        args.patterns = ['baseline', 'zero_scaling', 'stress_test', 'spike_test', 'wave_test']
    
    # Setup signal handler for graceful shutdown
    def signal_handler(sig, frame):
        logger.info("Received interrupt signal, shutting down...")
        sys.exit(0)
    
    signal.signal(signal.SIGINT, signal_handler)
    
    logger.info("Starting KEDA Performance Benchmarker")
    logger.info(f"Namespace: {args.namespace}")
    logger.info(f"Patterns: {args.patterns}")
    
    try:
        benchmarker = KedaPerformanceBenchmarker(args.namespace)
        
        # Run benchmark suite
        results = await benchmarker.run_benchmark_suite(args.patterns)
        
        # Export results
        json_file = benchmarker.export_results(results, 
            f"{args.output_dir}/{results.benchmark_id}_results.json")
        csv_file = benchmarker.export_csv_summary(results,
            f"{args.output_dir}/{results.benchmark_id}_summary.csv")
        
        # Print summary
        print("\n" + "="*80)
        print("KEDA PERFORMANCE BENCHMARK SUMMARY")
        print("="*80)
        print(f"Benchmark ID: {results.benchmark_id}")
        print(f"Duration: {results.end_time - results.start_time}")
        print(f"Patterns Executed: {results.summary['total_patterns']}")
        print(f"Total Requests: {results.summary['total_requests']}")
        print(f"Overall Success Rate: {results.summary['overall_success_rate']:.1%}")
        print(f"Average Response Time: {results.summary['avg_response_time']:.3f}s")
        print(f"Average P95 Response Time: {results.summary['avg_p95_response_time']:.3f}s")
        print(f"Max RPS Achieved: {results.summary['max_rps_achieved']:.1f}")
        print(f"Total Cold Starts: {results.summary['total_cold_starts']}")
        print(f"Results: {json_file}")
        print(f"CSV Summary: {csv_file}")
        
        # Show pattern details
        print(f"\nPATTERN DETAILS:")
        print("-" * 80)
        for pattern_name, details in results.summary['patterns_summary'].items():
            print(f"{pattern_name:20} | "
                  f"Requests: {details['requests']:6} | "
                  f"Success: {details['success_rate']:6.1%} | "
                  f"RPS: {details['rps']:6.1f} | "
                  f"Avg RT: {details['avg_response_time']:6.3f}s | "
                  f"P95 RT: {details['p95_response_time']:6.3f}s")
        
        # Show recommendations
        if results.recommendations:
            print(f"\nRECOMMENDATIONS:")
            print("-" * 80)
            for i, rec in enumerate(results.recommendations, 1):
                print(f"{i:2}. {rec}")
        
        print("="*80)
        
    except Exception as e:
        logger.error(f"Benchmark execution failed: {e}")
        sys.exit(1)

if __name__ == "__main__":
    asyncio.run(main())