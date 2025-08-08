#!/usr/bin/env python3
"""
KEDA Scaling Monitor
====================

Real-time monitoring tool for KEDA zero scaling scenarios.
Provides detailed insights into scaling decisions, HTTPScaledObject status,
and performance metrics during scaling events.

Features:
- Real-time KEDA scaling event monitoring
- HTTPScaledObject status tracking
- HPA creation/deletion monitoring
- KEDA operator event log analysis
- Scaling decision validation
- Metric collection for scaling triggers
- Performance impact analysis
- Interactive dashboard (optional)
"""

import asyncio
import time
import json
import argparse
import logging
from datetime import datetime, timedelta
from dataclasses import dataclass, asdict
from typing import Dict, List, Optional, Any, Tuple
import threading
import signal
import sys
from collections import defaultdict, deque
import kubernetes
from kubernetes import client, config, watch
from kubernetes.client.rest import ApiException

# Configure logging
logging.basicConfig(
    level=logging.INFO,
    format='%(asctime)s - %(name)s - %(levelname)s - %(message)s'
)
logger = logging.getLogger(__name__)

@dataclass
class ScalingMetric:
    """KEDA scaling metric data"""
    timestamp: datetime
    metric_name: str
    metric_value: float
    threshold: float
    deployment_name: str
    scaled_object_name: str
    decision: str  # 'scale_up', 'scale_down', 'no_change'

@dataclass
class HPAEvent:
    """HPA scaling event"""
    timestamp: datetime
    hpa_name: str
    event_type: str  # 'created', 'deleted', 'scaled'
    current_replicas: int
    desired_replicas: int
    message: str

@dataclass
class PodEvent:
    """Pod lifecycle event"""
    timestamp: datetime
    pod_name: str
    deployment_name: str
    event_type: str  # 'created', 'ready', 'deleted'
    node_name: Optional[str]
    start_time: Optional[datetime]
    ready_time: Optional[datetime]
    cold_start_duration: Optional[float]

@dataclass
class KEDAOperatorEvent:
    """KEDA operator event"""
    timestamp: datetime
    event_type: str
    reason: str
    message: str
    object_name: str
    object_kind: str

class KEDAScalingMonitor:
    """Comprehensive KEDA scaling monitor"""
    
    def __init__(self, namespace: str = "default", enable_dashboard: bool = False):
        # Initialize Kubernetes client
        try:
            config.load_incluster_config()
        except:
            config.load_kube_config()
        
        self.v1 = client.CoreV1Api()
        self.apps_v1 = client.AppsV1Api()
        self.custom_api = client.CustomObjectsApi()
        self.autoscaling_v2 = client.AutoscalingV2Api()
        
        self.namespace = namespace
        self.enable_dashboard = enable_dashboard
        
        # Event storage
        self.scaling_metrics: List[ScalingMetric] = []
        self.hpa_events: List[HPAEvent] = []
        self.pod_events: List[PodEvent] = []
        self.keda_events: List[KEDAOperatorEvent] = []
        
        # Monitoring state
        self.monitoring = False
        self.monitor_threads: List[threading.Thread] = []
        
        # Current state tracking
        self.current_deployments: Dict[str, Any] = {}
        self.current_hpas: Dict[str, Any] = {}
        self.current_scaled_objects: Dict[str, Any] = {}
        
        # Performance tracking
        self.scaling_performance: Dict[str, Dict] = defaultdict(dict)
    
    def start_monitoring(self):
        """Start comprehensive monitoring"""
        self.monitoring = True
        
        # Start individual monitoring threads
        monitors = [
            ('deployment_monitor', self._monitor_deployments),
            ('hpa_monitor', self._monitor_hpas),
            ('pod_monitor', self._monitor_pods),
            ('scaled_object_monitor', self._monitor_scaled_objects),
            ('keda_events_monitor', self._monitor_keda_events),
            ('performance_calculator', self._calculate_performance_metrics)
        ]
        
        for name, monitor_func in monitors:
            thread = threading.Thread(target=monitor_func, name=name)
            thread.daemon = True
            thread.start()
            self.monitor_threads.append(thread)
        
        logger.info(f"Started KEDA scaling monitor with {len(monitors)} monitoring threads")
    
    def stop_monitoring(self):
        """Stop monitoring"""
        self.monitoring = False
        
        # Wait for threads to complete
        for thread in self.monitor_threads:
            thread.join(timeout=5)
        
        logger.info("KEDA scaling monitor stopped")
    
    def _monitor_deployments(self):
        """Monitor deployment scaling events"""
        w = watch.Watch()
        
        while self.monitoring:
            try:
                for event in w.stream(
                    self.apps_v1.list_namespaced_deployment,
                    namespace=self.namespace,
                    label_selector="scaling-type=zero-scaling",
                    timeout_seconds=10
                ):
                    if not self.monitoring:
                        break
                    
                    deployment = event['object']
                    event_type = event['type']
                    deployment_name = deployment.metadata.name
                    
                    # Track deployment changes
                    current_replicas = deployment.status.ready_replicas or 0
                    desired_replicas = deployment.spec.replicas
                    
                    # Record scaling events
                    if event_type in ['MODIFIED'] and deployment_name in self.current_deployments:
                        prev_replicas = self.current_deployments[deployment_name].get('replicas', 0)
                        
                        if current_replicas != prev_replicas:
                            # Scaling event detected
                            scaling_direction = 'scale_up' if current_replicas > prev_replicas else 'scale_down'
                            
                            # Create scaling metric
                            metric = ScalingMetric(
                                timestamp=datetime.now(),
                                metric_name='replica_count',
                                metric_value=current_replicas,
                                threshold=desired_replicas,
                                deployment_name=deployment_name,
                                scaled_object_name=f"{deployment_name}-scaledobject",
                                decision=scaling_direction
                            )
                            self.scaling_metrics.append(metric)
                            
                            logger.info(f"Scaling event: {deployment_name} {prev_replicas} -> {current_replicas}")
                    
                    # Update current state
                    self.current_deployments[deployment_name] = {
                        'replicas': current_replicas,
                        'desired_replicas': desired_replicas,
                        'last_update': datetime.now(),
                        'conditions': deployment.status.conditions or []
                    }
                    
            except ApiException as e:
                if e.status != 410:  # Ignore resource version too old
                    logger.error(f"Error monitoring deployments: {e}")
            except Exception as e:
                logger.error(f"Unexpected error in deployment monitor: {e}")
                time.sleep(5)
    
    def _monitor_hpas(self):
        """Monitor HPA creation/deletion and scaling decisions"""
        w = watch.Watch()
        
        while self.monitoring:
            try:
                for event in w.stream(
                    self.autoscaling_v2.list_namespaced_horizontal_pod_autoscaler,
                    namespace=self.namespace,
                    timeout_seconds=10
                ):
                    if not self.monitoring:
                        break
                    
                    hpa = event['object']
                    event_type = event['type']
                    hpa_name = hpa.metadata.name
                    
                    current_replicas = hpa.status.current_replicas or 0
                    desired_replicas = hpa.status.desired_replicas or 0
                    
                    # Record HPA events
                    hpa_event = HPAEvent(
                        timestamp=datetime.now(),
                        hpa_name=hpa_name,
                        event_type=event_type.lower(),
                        current_replicas=current_replicas,
                        desired_replicas=desired_replicas,
                        message=f"HPA {event_type}: {current_replicas} -> {desired_replicas}"
                    )
                    self.hpa_events.append(hpa_event)
                    
                    # Update current state
                    self.current_hpas[hpa_name] = {
                        'current_replicas': current_replicas,
                        'desired_replicas': desired_replicas,
                        'min_replicas': hpa.spec.min_replicas,
                        'max_replicas': hpa.spec.max_replicas,
                        'last_scale_time': hpa.status.last_scale_time,
                        'conditions': hpa.status.conditions or []
                    }
                    
                    logger.debug(f"HPA event: {hpa_name} {event_type} - {current_replicas}/{desired_replicas}")
                    
            except ApiException as e:
                if e.status != 410:
                    logger.error(f"Error monitoring HPAs: {e}")
            except Exception as e:
                logger.error(f"Unexpected error in HPA monitor: {e}")
                time.sleep(5)
    
    def _monitor_pods(self):
        """Monitor pod lifecycle events"""
        w = watch.Watch()
        
        while self.monitoring:
            try:
                for event in w.stream(
                    self.v1.list_namespaced_pod,
                    namespace=self.namespace,
                    label_selector="scaling-type=zero-scaling",
                    timeout_seconds=10
                ):
                    if not self.monitoring:
                        break
                    
                    pod = event['object']
                    event_type = event['type']
                    pod_name = pod.metadata.name
                    deployment_name = pod.metadata.labels.get('app', 'unknown')
                    
                    # Track pod lifecycle
                    pod_event = PodEvent(
                        timestamp=datetime.now(),
                        pod_name=pod_name,
                        deployment_name=deployment_name,
                        event_type=event_type.lower(),
                        node_name=pod.spec.node_name,
                        start_time=pod.status.start_time,
                        ready_time=None,
                        cold_start_duration=None
                    )
                    
                    # Calculate cold start duration
                    if pod.status.start_time and pod.status.container_statuses:
                        for container_status in pod.status.container_statuses:
                            if container_status.ready and container_status.state.running:
                                started_at = container_status.state.running.started_at
                                if started_at:
                                    cold_start = (started_at - pod.status.start_time).total_seconds()
                                    pod_event.cold_start_duration = cold_start
                                    pod_event.ready_time = started_at
                                    break
                    
                    self.pod_events.append(pod_event)
                    
                    logger.debug(f"Pod event: {pod_name} {event_type} on {pod.spec.node_name}")
                    
            except ApiException as e:
                if e.status != 410:
                    logger.error(f"Error monitoring pods: {e}")
            except Exception as e:
                logger.error(f"Unexpected error in pod monitor: {e}")
                time.sleep(5)
    
    def _monitor_scaled_objects(self):
        """Monitor KEDA ScaledObject status"""
        while self.monitoring:
            try:
                # Get ScaledObjects
                scaled_objects = self.custom_api.list_namespaced_custom_object(
                    group="keda.sh",
                    version="v1alpha1",
                    namespace=self.namespace,
                    plural="scaledobjects"
                )
                
                for so in scaled_objects.get('items', []):
                    so_name = so['metadata']['name']
                    
                    # Extract scaling metrics
                    status = so.get('status', {})
                    external_metrics = status.get('externalMetricNames', [])
                    
                    # Update current state
                    self.current_scaled_objects[so_name] = {
                        'target_deployment': so['spec']['scaleTargetRef']['name'],
                        'min_replicas': so['spec'].get('minReplicaCount', 0),
                        'max_replicas': so['spec'].get('maxReplicaCount', 100),
                        'triggers': so['spec'].get('triggers', []),
                        'status': status,
                        'last_update': datetime.now()
                    }
                    
                    logger.debug(f"ScaledObject {so_name} status updated")
                
                time.sleep(10)  # Check every 10 seconds
                
            except ApiException as e:
                logger.error(f"Error monitoring ScaledObjects: {e}")
                time.sleep(10)
            except Exception as e:
                logger.error(f"Unexpected error in ScaledObject monitor: {e}")
                time.sleep(10)
    
    def _monitor_keda_events(self):
        """Monitor KEDA operator events"""
        w = watch.Watch()
        
        while self.monitoring:
            try:
                for event in w.stream(
                    self.v1.list_namespaced_event,
                    namespace=self.namespace,
                    timeout_seconds=10
                ):
                    if not self.monitoring:
                        break
                    
                    k8s_event = event['object']
                    
                    # Filter KEDA-related events
                    if ('keda' in k8s_event.source.component.lower() or 
                        'scaledobject' in k8s_event.involved_object.kind.lower() or
                        'hpa' in k8s_event.involved_object.kind.lower()):
                        
                        keda_event = KEDAOperatorEvent(
                            timestamp=k8s_event.first_timestamp or datetime.now(),
                            event_type=k8s_event.type,
                            reason=k8s_event.reason,
                            message=k8s_event.message,
                            object_name=k8s_event.involved_object.name,
                            object_kind=k8s_event.involved_object.kind
                        )
                        
                        self.keda_events.append(keda_event)
                        
                        logger.debug(f"KEDA event: {keda_event.reason} - {keda_event.message}")
                    
            except ApiException as e:
                if e.status != 410:
                    logger.error(f"Error monitoring KEDA events: {e}")
            except Exception as e:
                logger.error(f"Unexpected error in KEDA events monitor: {e}")
                time.sleep(5)
    
    def _calculate_performance_metrics(self):
        """Calculate scaling performance metrics"""
        while self.monitoring:
            try:
                # Calculate scaling performance for each deployment
                for deployment_name in self.current_deployments.keys():
                    self._calculate_deployment_performance(deployment_name)
                
                time.sleep(5)  # Calculate every 5 seconds
                
            except Exception as e:
                logger.error(f"Error calculating performance metrics: {e}")
                time.sleep(5)
    
    def _calculate_deployment_performance(self, deployment_name: str):
        """Calculate performance metrics for a specific deployment"""
        # Get recent events for this deployment
        recent_scaling = [m for m in self.scaling_metrics[-100:] 
                         if m.deployment_name == deployment_name]
        recent_pods = [p for p in self.pod_events[-50:] 
                      if p.deployment_name == deployment_name]
        
        if recent_scaling and recent_pods:
            # Calculate average cold start time
            cold_starts = [p.cold_start_duration for p in recent_pods 
                          if p.cold_start_duration is not None]
            
            # Calculate scaling frequency
            scaling_events = len([m for m in recent_scaling 
                                if m.decision in ['scale_up', 'scale_down']])
            
            self.scaling_performance[deployment_name] = {
                'avg_cold_start': sum(cold_starts) / len(cold_starts) if cold_starts else 0,
                'min_cold_start': min(cold_starts) if cold_starts else 0,
                'max_cold_start': max(cold_starts) if cold_starts else 0,
                'scaling_events': scaling_events,
                'last_updated': datetime.now()
            }
    
    def get_real_time_status(self) -> Dict[str, Any]:
        """Get current real-time scaling status"""
        return {
            'timestamp': datetime.now().isoformat(),
            'deployments': self.current_deployments,
            'hpas': self.current_hpas,
            'scaled_objects': self.current_scaled_objects,
            'performance_metrics': self.scaling_performance,
            'event_counts': {
                'scaling_metrics': len(self.scaling_metrics),
                'hpa_events': len(self.hpa_events),
                'pod_events': len(self.pod_events),
                'keda_events': len(self.keda_events)
            }
        }
    
    def get_scaling_timeline(self, deployment_name: str = None, 
                           hours: int = 1) -> List[Dict[str, Any]]:
        """Get scaling timeline for analysis"""
        cutoff = datetime.now() - timedelta(hours=hours)
        
        timeline = []
        
        # Add scaling metrics
        for metric in self.scaling_metrics:
            if metric.timestamp > cutoff:
                if not deployment_name or metric.deployment_name == deployment_name:
                    timeline.append({
                        'timestamp': metric.timestamp,
                        'type': 'scaling_decision',
                        'deployment': metric.deployment_name,
                        'decision': metric.decision,
                        'value': metric.metric_value,
                        'threshold': metric.threshold
                    })
        
        # Add pod events
        for pod_event in self.pod_events:
            if pod_event.timestamp > cutoff:
                if not deployment_name or pod_event.deployment_name == deployment_name:
                    timeline.append({
                        'timestamp': pod_event.timestamp,
                        'type': 'pod_event',
                        'deployment': pod_event.deployment_name,
                        'event': pod_event.event_type,
                        'pod_name': pod_event.pod_name,
                        'cold_start': pod_event.cold_start_duration
                    })
        
        # Sort by timestamp
        timeline.sort(key=lambda x: x['timestamp'])
        return timeline
    
    def generate_summary_report(self) -> Dict[str, Any]:
        """Generate comprehensive monitoring summary"""
        report = {
            'monitoring_duration': (datetime.now() - 
                                  min(self.scaling_metrics[0].timestamp 
                                      if self.scaling_metrics else datetime.now(),
                                      self.pod_events[0].timestamp 
                                      if self.pod_events else datetime.now())),
            'deployments_monitored': list(self.current_deployments.keys()),
            'total_scaling_events': len([m for m in self.scaling_metrics 
                                       if m.decision != 'no_change']),
            'total_pod_events': len(self.pod_events),
            'performance_summary': self.scaling_performance.copy(),
            'current_status': self.get_real_time_status(),
            'scaling_patterns': self._analyze_scaling_patterns(),
            'recommendations': self._generate_monitoring_recommendations()
        }
        
        return report
    
    def _analyze_scaling_patterns(self) -> Dict[str, Any]:
        """Analyze scaling patterns and behaviors"""
        patterns = {}
        
        for deployment_name in self.current_deployments.keys():
            deployment_scaling = [m for m in self.scaling_metrics 
                                if m.deployment_name == deployment_name]
            
            if deployment_scaling:
                scale_ups = len([m for m in deployment_scaling if m.decision == 'scale_up'])
                scale_downs = len([m for m in deployment_scaling if m.decision == 'scale_down'])
                
                # Calculate scaling frequency
                if len(deployment_scaling) > 1:
                    time_span = (deployment_scaling[-1].timestamp - 
                               deployment_scaling[0].timestamp).total_seconds()
                    frequency = len(deployment_scaling) / (time_span / 3600)  # events per hour
                else:
                    frequency = 0
                
                patterns[deployment_name] = {
                    'scale_ups': scale_ups,
                    'scale_downs': scale_downs,
                    'scaling_frequency': frequency,
                    'total_events': len(deployment_scaling),
                    'pattern_analysis': 'stable' if frequency < 1 else 
                                      'moderate' if frequency < 10 else 'high_churn'
                }
        
        return patterns
    
    def _generate_monitoring_recommendations(self) -> List[str]:
        """Generate recommendations based on monitoring data"""
        recommendations = []
        
        # Analyze cold start times
        for deployment, perf in self.scaling_performance.items():
            if perf.get('avg_cold_start', 0) > 10:
                recommendations.append(
                    f"High cold start time for {deployment} ({perf['avg_cold_start']:.1f}s). "
                    "Consider optimizing container startup or using init containers."
                )
        
        # Analyze scaling patterns
        patterns = self._analyze_scaling_patterns()
        for deployment, pattern in patterns.items():
            if pattern['pattern_analysis'] == 'high_churn':
                recommendations.append(
                    f"High scaling frequency for {deployment} ({pattern['scaling_frequency']:.1f}/hr). "
                    "Consider adjusting KEDA trigger thresholds or stabilization windows."
                )
        
        # Check for idle HPAs
        inactive_hpas = [name for name, hpa in self.current_hpas.items() 
                        if hpa.get('current_replicas', 0) == 0]
        
        if inactive_hpas:
            recommendations.append(
                f"HPAs with zero replicas: {', '.join(inactive_hpas)}. "
                "Verify traffic is reaching these services or KEDA configuration."
            )
        
        return recommendations
    
    def export_events(self, filename: str = None) -> str:
        """Export all monitoring events to JSON file"""
        if not filename:
            timestamp = datetime.now().strftime("%Y%m%d_%H%M%S")
            filename = f"keda_monitor_events_{timestamp}.json"
        
        export_data = {
            'export_time': datetime.now().isoformat(),
            'scaling_metrics': [asdict(m) for m in self.scaling_metrics],
            'hpa_events': [asdict(e) for e in self.hpa_events],
            'pod_events': [asdict(e) for e in self.pod_events],
            'keda_events': [asdict(e) for e in self.keda_events],
            'performance_metrics': self.scaling_performance,
            'summary_report': self.generate_summary_report()
        }
        
        with open(filename, 'w') as f:
            json.dump(export_data, f, indent=2, default=str)
        
        logger.info(f"Monitoring events exported to {filename}")
        return filename

def print_real_time_dashboard(monitor: KEDAScalingMonitor):
    """Print real-time dashboard (simple text-based)"""
    while monitor.monitoring:
        try:
            # Clear screen (works on most terminals)
            print("\033[2J\033[H")
            
            status = monitor.get_real_time_status()
            
            print("=" * 80)
            print(f"KEDA SCALING MONITOR DASHBOARD - {status['timestamp']}")
            print("=" * 80)
            
            # Deployments status
            print("\nDEPLOYMENTS:")
            print("-" * 40)
            for name, deployment in status['deployments'].items():
                print(f"  {name:30} {deployment['replicas']:2}/{deployment['desired_replicas']:2} replicas")
            
            # HPA status
            print("\nHPAs:")
            print("-" * 40)
            for name, hpa in status['hpas'].items():
                print(f"  {name:30} {hpa['current_replicas']:2}/{hpa['desired_replicas']:2} "
                      f"(min:{hpa['min_replicas']}, max:{hpa['max_replicas']})")
            
            # Performance metrics
            print("\nPERFORMANCE METRICS:")
            print("-" * 40)
            for name, perf in status['performance_metrics'].items():
                cold_start = perf.get('avg_cold_start', 0)
                scaling_events = perf.get('scaling_events', 0)
                print(f"  {name:30} Cold Start: {cold_start:5.2f}s  Events: {scaling_events:3}")
            
            # Event counts
            print("\nEVENT COUNTS:")
            print("-" * 40)
            for event_type, count in status['event_counts'].items():
                print(f"  {event_type:30} {count:5}")
            
            print("\nPress Ctrl+C to stop monitoring...")
            
            time.sleep(5)
            
        except KeyboardInterrupt:
            break
        except Exception as e:
            print(f"Dashboard error: {e}")
            time.sleep(5)

async def main():
    """Main monitoring function"""
    parser = argparse.ArgumentParser(description='KEDA Scaling Monitor')
    parser.add_argument('--namespace', '-n', default='default', help='Kubernetes namespace')
    parser.add_argument('--duration', '-d', type=int, help='Monitoring duration in seconds')
    parser.add_argument('--dashboard', action='store_true', help='Enable real-time dashboard')
    parser.add_argument('--export-interval', type=int, default=300, help='Export interval in seconds')
    parser.add_argument('--output-dir', default='.', help='Output directory for exports')
    parser.add_argument('--verbose', '-v', action='store_true', help='Verbose logging')
    
    args = parser.parse_args()
    
    if args.verbose:
        logging.getLogger().setLevel(logging.DEBUG)
    
    # Setup signal handler for graceful shutdown
    monitor = None
    
    def signal_handler(sig, frame):
        logger.info("Received interrupt signal, shutting down...")
        if monitor:
            monitor.stop_monitoring()
            # Generate final report
            report = monitor.generate_summary_report()
            filename = monitor.export_events()
            print(f"\nFinal report exported to: {filename}")
        sys.exit(0)
    
    signal.signal(signal.SIGINT, signal_handler)
    
    logger.info("Starting KEDA Scaling Monitor")
    
    try:
        # Create and start monitor
        monitor = KEDAScalingMonitor(namespace=args.namespace, enable_dashboard=args.dashboard)
        monitor.start_monitoring()
        
        # Start dashboard if requested
        if args.dashboard:
            dashboard_thread = threading.Thread(target=print_real_time_dashboard, args=(monitor,))
            dashboard_thread.daemon = True
            dashboard_thread.start()
        
        # Main monitoring loop
        start_time = time.time()
        last_export = start_time
        
        while True:
            current_time = time.time()
            
            # Check if we should stop (duration limit)
            if args.duration and (current_time - start_time) >= args.duration:
                logger.info(f"Monitoring duration ({args.duration}s) completed")
                break
            
            # Export data periodically
            if current_time - last_export >= args.export_interval:
                filename = monitor.export_events()
                logger.info(f"Periodic export completed: {filename}")
                last_export = current_time
            
            # Print periodic status (if not in dashboard mode)
            if not args.dashboard:
                status = monitor.get_real_time_status()
                logger.info(f"Monitoring status - Events: {sum(status['event_counts'].values())}, "
                           f"Deployments: {len(status['deployments'])}")
            
            time.sleep(10)  # Main loop interval
            
    except Exception as e:
        logger.error(f"Monitoring failed: {e}")
        sys.exit(1)
    
    finally:
        if monitor:
            monitor.stop_monitoring()
            # Generate final report
            report = monitor.generate_summary_report()
            filename = monitor.export_events()
            
            print("\n" + "="*60)
            print("KEDA MONITORING SESSION SUMMARY")
            print("="*60)
            print(f"Duration: {report['monitoring_duration']}")
            print(f"Deployments: {len(report['deployments_monitored'])}")
            print(f"Scaling Events: {report['total_scaling_events']}")
            print(f"Pod Events: {report['total_pod_events']}")
            print(f"Export File: {filename}")
            
            if report['recommendations']:
                print("\nRECOMMENDATIONS:")
                for i, rec in enumerate(report['recommendations'], 1):
                    print(f"  {i}. {rec}")
            
            print("="*60)

if __name__ == "__main__":
    asyncio.run(main())