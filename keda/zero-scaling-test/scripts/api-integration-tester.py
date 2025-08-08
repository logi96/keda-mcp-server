#!/usr/bin/env python3
"""
KEDA MCP API Integration Tester
===============================

Comprehensive API integration testing for KEDA MCP server endpoints.
Tests all K8s-related API endpoints and validates agent functionality
for the K8s Intelligent Operations System.

Features:
- API endpoint discovery and validation
- Request/response model testing
- Agent integration validation
- Performance benchmarking
- Error handling verification
- Concurrent request testing
- MCP service integration testing
"""

import asyncio
import aiohttp
import json
import argparse
import logging
import time
import statistics
from datetime import datetime
from dataclasses import dataclass, asdict, field
from typing import Dict, List, Optional, Any, Tuple
import sys
from pathlib import Path
import urllib.parse

# Configure logging
logging.basicConfig(
    level=logging.INFO,
    format='%(asctime)s - %(name)s - %(levelname)s - %(message)s'
)
logger = logging.getLogger(__name__)

@dataclass
class APIEndpoint:
    """API endpoint configuration"""
    path: str
    method: str
    description: str
    requires_auth: bool = False
    expected_status_codes: List[int] = field(default_factory=lambda: [200])
    payload_template: Optional[Dict[str, Any]] = None
    headers: Dict[str, str] = field(default_factory=dict)
    timeout: float = 30.0

@dataclass
class APITestResult:
    """API test result"""
    endpoint: APIEndpoint
    success: bool
    status_code: int
    response_time: float
    response_size: int
    error_message: Optional[str] = None
    response_data: Optional[Dict[str, Any]] = None
    timestamp: datetime = field(default_factory=datetime.now)

@dataclass
class TestSession:
    """API testing session"""
    base_url: str
    session_id: str
    start_time: datetime
    results: List[APITestResult] = field(default_factory=list)
    summary: Dict[str, Any] = field(default_factory=dict)
    end_time: Optional[datetime] = None

class KEDAMCPAPITester:
    """Main API integration tester for KEDA MCP server"""
    
    def __init__(self, base_url: str, auth_token: Optional[str] = None):
        self.base_url = base_url.rstrip('/')
        self.auth_token = auth_token
        self.session: Optional[aiohttp.ClientSession] = None
        
        # Define API endpoints for testing
        self.api_endpoints = self._create_api_endpoints()
    
    def _create_api_endpoints(self) -> List[APIEndpoint]:
        """Create comprehensive list of API endpoints to test"""
        return [
            # Health and status endpoints
            APIEndpoint(
                path="/health",
                method="GET",
                description="Health check endpoint"
            ),
            APIEndpoint(
                path="/api/status",
                method="GET",
                description="API status endpoint"
            ),
            
            # K8s cluster operations
            APIEndpoint(
                path="/api/k8s/clusters",
                method="GET",
                description="List Kubernetes clusters"
            ),
            APIEndpoint(
                path="/api/k8s/cluster/info",
                method="GET",
                description="Get cluster information"
            ),
            APIEndpoint(
                path="/api/k8s/nodes",
                method="GET",
                description="List cluster nodes"
            ),
            APIEndpoint(
                path="/api/k8s/namespaces",
                method="GET",
                description="List namespaces"
            ),
            
            # KEDA specific endpoints
            APIEndpoint(
                path="/api/k8s/keda/scaledobjects",
                method="GET",
                description="List KEDA ScaledObjects"
            ),
            APIEndpoint(
                path="/api/k8s/keda/hpa",
                method="GET",
                description="List Horizontal Pod Autoscalers"
            ),
            APIEndpoint(
                path="/api/k8s/keda/status",
                method="GET",
                description="Get KEDA operator status"
            ),
            
            # Deployment operations
            APIEndpoint(
                path="/api/k8s/deployments",
                method="GET",
                description="List deployments"
            ),
            APIEndpoint(
                path="/api/k8s/deployments/default/zero-app-c",
                method="GET",
                description="Get specific deployment details"
            ),
            APIEndpoint(
                path="/api/k8s/pods",
                method="GET",
                description="List pods"
            ),
            APIEndpoint(
                path="/api/k8s/services",
                method="GET",
                description="List services"
            ),
            
            # Agent operations
            APIEndpoint(
                path="/api/agents/k8s-master-orchestrator",
                method="GET",
                description="Get K8s master orchestrator agent status"
            ),
            APIEndpoint(
                path="/api/agents/k8s-ops-agent",
                method="GET",
                description="Get K8s operations agent status"
            ),
            APIEndpoint(
                path="/api/agents/k8s-security-agent",
                method="GET",
                description="Get K8s security agent status"
            ),
            APIEndpoint(
                path="/api/agents/k8s-deployment-agent",
                method="GET",
                description="Get K8s deployment agent status"
            ),
            
            # Performance analysis endpoints
            APIEndpoint(
                path="/api/k8s/metrics/pods",
                method="GET",
                description="Get pod metrics"
            ),
            APIEndpoint(
                path="/api/k8s/metrics/nodes",
                method="GET",
                description="Get node metrics"
            ),
            APIEndpoint(
                path="/api/k8s/performance/analysis",
                method="GET",
                description="Get performance analysis"
            ),
            
            # Scaling operations
            APIEndpoint(
                path="/api/k8s/scaling/recommendations",
                method="GET",
                description="Get scaling recommendations"
            ),
            APIEndpoint(
                path="/api/k8s/scaling/history",
                method="GET",
                description="Get scaling history"
            ),
            
            # Security scanning
            APIEndpoint(
                path="/api/k8s/security/scan",
                method="GET",
                description="Get security scan results"
            ),
            APIEndpoint(
                path="/api/k8s/security/vulnerabilities",
                method="GET",
                description="List security vulnerabilities"
            ),
            
            # Log collection
            APIEndpoint(
                path="/api/k8s/logs/pods",
                method="GET",
                description="Collect pod logs"
            ),
            APIEndpoint(
                path="/api/k8s/logs/events",
                method="GET",
                description="Get cluster events"
            ),
            
            # POST endpoints for operations
            APIEndpoint(
                path="/api/k8s/scaling/trigger",
                method="POST",
                description="Trigger scaling operation",
                payload_template={
                    "deployment": "zero-app-c",
                    "namespace": "default",
                    "replicas": 1
                }
            ),
            APIEndpoint(
                path="/api/k8s/analysis/request",
                method="POST",
                description="Request performance analysis",
                payload_template={
                    "namespace": "default",
                    "duration": "5m"
                }
            ),
            
            # WebSocket endpoints (tested as HTTP first)
            APIEndpoint(
                path="/api/k8s/events/stream",
                method="GET",
                description="Event streaming endpoint"
            ),
            APIEndpoint(
                path="/api/k8s/metrics/stream",
                method="GET",
                description="Metrics streaming endpoint"
            ),
        ]
    
    async def __aenter__(self):
        """Async context manager entry"""
        timeout = aiohttp.ClientTimeout(total=60, connect=30)
        headers = {'Content-Type': 'application/json'}
        
        if self.auth_token:
            headers['Authorization'] = f'Bearer {self.auth_token}'
        
        self.session = aiohttp.ClientSession(
            timeout=timeout,
            headers=headers
        )
        return self
    
    async def __aexit__(self, exc_type, exc_val, exc_tb):
        """Async context manager exit"""
        if self.session:
            await self.session.close()
    
    async def test_endpoint(self, endpoint: APIEndpoint) -> APITestResult:
        """Test a single API endpoint"""
        logger.debug(f"Testing endpoint: {endpoint.method} {endpoint.path}")
        
        start_time = time.time()
        url = f"{self.base_url}{endpoint.path}"
        
        try:
            # Prepare request parameters
            kwargs = {
                'timeout': aiohttp.ClientTimeout(total=endpoint.timeout)
            }
            
            if endpoint.method == 'POST' and endpoint.payload_template:
                kwargs['json'] = endpoint.payload_template
            
            # Add custom headers
            if endpoint.headers:
                kwargs['headers'] = endpoint.headers
            
            # Make request
            async with getattr(self.session, endpoint.method.lower())(url, **kwargs) as response:
                response_time = time.time() - start_time
                response_size = len(await response.read())
                
                # Try to parse JSON response
                response_data = None
                try:
                    response_data = await response.json()
                except:
                    pass
                
                # Determine success
                success = response.status in endpoint.expected_status_codes
                
                result = APITestResult(
                    endpoint=endpoint,
                    success=success,
                    status_code=response.status,
                    response_time=response_time,
                    response_size=response_size,
                    response_data=response_data
                )
                
                if not success:
                    result.error_message = f"Unexpected status code: {response.status}"
                
                logger.debug(f"Endpoint {endpoint.path} - Status: {response.status}, Time: {response_time:.3f}s")
                return result
                
        except asyncio.TimeoutError:
            response_time = time.time() - start_time
            return APITestResult(
                endpoint=endpoint,
                success=False,
                status_code=0,
                response_time=response_time,
                response_size=0,
                error_message="Request timeout"
            )
        except Exception as e:
            response_time = time.time() - start_time
            return APITestResult(
                endpoint=endpoint,
                success=False,
                status_code=0,
                response_time=response_time,
                response_size=0,
                error_message=str(e)
            )
    
    async def test_all_endpoints(self, concurrent_limit: int = 5) -> TestSession:
        """Test all API endpoints"""
        session_id = f"api_test_{datetime.now().strftime('%Y%m%d_%H%M%S')}"
        session = TestSession(
            base_url=self.base_url,
            session_id=session_id,
            start_time=datetime.now()
        )
        
        logger.info(f"Starting API integration test session: {session_id}")
        logger.info(f"Testing {len(self.api_endpoints)} endpoints")
        
        # Test endpoints with concurrency limit
        semaphore = asyncio.Semaphore(concurrent_limit)
        
        async def test_with_semaphore(endpoint):
            async with semaphore:
                return await self.test_endpoint(endpoint)
        
        # Execute tests
        tasks = [test_with_semaphore(endpoint) for endpoint in self.api_endpoints]
        results = await asyncio.gather(*tasks, return_exceptions=True)
        
        # Process results
        for i, result in enumerate(results):
            if isinstance(result, Exception):
                # Create failed result for exceptions
                session.results.append(APITestResult(
                    endpoint=self.api_endpoints[i],
                    success=False,
                    status_code=0,
                    response_time=0.0,
                    response_size=0,
                    error_message=str(result)
                ))
            else:
                session.results.append(result)
        
        session.end_time = datetime.now()
        session.summary = self._generate_session_summary(session)
        
        logger.info(f"API test session completed: {session_id}")
        return session
    
    async def performance_test(self, endpoint_path: str, 
                             concurrent_requests: int = 10,
                             total_requests: int = 100) -> Dict[str, Any]:
        """Perform performance testing on specific endpoint"""
        logger.info(f"Performance testing endpoint: {endpoint_path}")
        
        endpoint = next((ep for ep in self.api_endpoints if ep.path == endpoint_path), None)
        if not endpoint:
            raise ValueError(f"Endpoint not found: {endpoint_path}")
        
        start_time = datetime.now()
        results = []
        
        # Create semaphore for concurrency control
        semaphore = asyncio.Semaphore(concurrent_requests)
        
        async def make_request():
            async with semaphore:
                return await self.test_endpoint(endpoint)
        
        # Execute performance test
        tasks = [make_request() for _ in range(total_requests)]
        test_results = await asyncio.gather(*tasks, return_exceptions=True)
        
        # Process results
        successful_results = []
        failed_results = []
        
        for result in test_results:
            if isinstance(result, Exception):
                failed_results.append(str(result))
            elif result.success:
                successful_results.append(result)
                results.append(result.response_time)
            else:
                failed_results.append(result.error_message or "Unknown error")
        
        end_time = datetime.now()
        total_duration = (end_time - start_time).total_seconds()
        
        # Calculate performance metrics
        if results:
            sorted_times = sorted(results)
            performance_metrics = {
                'endpoint': endpoint_path,
                'total_requests': total_requests,
                'successful_requests': len(successful_results),
                'failed_requests': len(failed_results),
                'success_rate': len(successful_results) / total_requests,
                'total_duration': total_duration,
                'requests_per_second': len(successful_results) / total_duration,
                'avg_response_time': statistics.mean(results),
                'min_response_time': min(results),
                'max_response_time': max(results),
                'p50_response_time': sorted_times[int(len(sorted_times) * 0.5)],
                'p95_response_time': sorted_times[int(len(sorted_times) * 0.95)],
                'p99_response_time': sorted_times[int(len(sorted_times) * 0.99)],
                'concurrent_requests': concurrent_requests,
                'errors': failed_results[:10]  # First 10 errors
            }
        else:
            performance_metrics = {
                'endpoint': endpoint_path,
                'total_requests': total_requests,
                'successful_requests': 0,
                'failed_requests': len(failed_results),
                'success_rate': 0.0,
                'total_duration': total_duration,
                'requests_per_second': 0.0,
                'errors': failed_results
            }
        
        return performance_metrics
    
    def _generate_session_summary(self, session: TestSession) -> Dict[str, Any]:
        """Generate test session summary"""
        total_tests = len(session.results)
        successful_tests = len([r for r in session.results if r.success])
        failed_tests = total_tests - successful_tests
        
        response_times = [r.response_time for r in session.results if r.success]
        
        duration = (session.end_time - session.start_time) if session.end_time else 0
        
        summary = {
            'session_id': session.session_id,
            'base_url': session.base_url,
            'start_time': session.start_time.isoformat(),
            'end_time': session.end_time.isoformat() if session.end_time else None,
            'duration': duration.total_seconds() if hasattr(duration, 'total_seconds') else 0,
            'total_endpoints': total_tests,
            'successful_endpoints': successful_tests,
            'failed_endpoints': failed_tests,
            'success_rate': successful_tests / total_tests if total_tests > 0 else 0,
            'avg_response_time': statistics.mean(response_times) if response_times else 0,
            'total_data_transferred': sum(r.response_size for r in session.results),
        }
        
        # Group results by status code
        status_codes = {}
        for result in session.results:
            code = result.status_code
            if code not in status_codes:
                status_codes[code] = 0
            status_codes[code] += 1
        
        summary['status_code_distribution'] = status_codes
        
        # Group results by endpoint category
        categories = {
            'health': [],
            'k8s_operations': [],
            'keda_specific': [],
            'agents': [],
            'metrics': [],
            'security': [],
            'other': []
        }
        
        for result in session.results:
            path = result.endpoint.path
            if '/health' in path or '/status' in path:
                categories['health'].append(result)
            elif '/agents/' in path:
                categories['agents'].append(result)
            elif '/keda/' in path:
                categories['keda_specific'].append(result)
            elif '/metrics/' in path or '/performance/' in path:
                categories['metrics'].append(result)
            elif '/security/' in path:
                categories['security'].append(result)
            elif '/k8s/' in path:
                categories['k8s_operations'].append(result)
            else:
                categories['other'].append(result)
        
        category_summary = {}
        for category, results in categories.items():
            if results:
                successful = len([r for r in results if r.success])
                category_summary[category] = {
                    'total': len(results),
                    'successful': successful,
                    'success_rate': successful / len(results)
                }
        
        summary['category_breakdown'] = category_summary
        
        return summary
    
    def export_results(self, session: TestSession, filename: str = None) -> str:
        """Export test results to JSON file"""
        if not filename:
            filename = f"{session.session_id}_results.json"
        
        # Convert to serializable format
        export_data = {
            'session': {
                'session_id': session.session_id,
                'base_url': session.base_url,
                'start_time': session.start_time.isoformat(),
                'end_time': session.end_time.isoformat() if session.end_time else None
            },
            'summary': session.summary,
            'results': []
        }
        
        for result in session.results:
            export_data['results'].append({
                'endpoint': {
                    'path': result.endpoint.path,
                    'method': result.endpoint.method,
                    'description': result.endpoint.description
                },
                'success': result.success,
                'status_code': result.status_code,
                'response_time': result.response_time,
                'response_size': result.response_size,
                'error_message': result.error_message,
                'timestamp': result.timestamp.isoformat()
            })
        
        with open(filename, 'w') as f:
            json.dump(export_data, f, indent=2)
        
        logger.info(f"Test results exported to {filename}")
        return filename

async def main():
    """Main API tester execution"""
    parser = argparse.ArgumentParser(description='KEDA MCP API Integration Tester')
    parser.add_argument('--base-url', '-u', required=True,
                       help='Base URL of KEDA MCP server (e.g., http://localhost:8000)')
    parser.add_argument('--auth-token', '-t', help='Authentication token')
    parser.add_argument('--output-dir', '-o', default='.', help='Output directory')
    parser.add_argument('--concurrent-limit', '-c', type=int, default=5,
                       help='Concurrent request limit')
    parser.add_argument('--performance-test', '-p', 
                       help='Run performance test on specific endpoint')
    parser.add_argument('--performance-requests', type=int, default=100,
                       help='Number of requests for performance test')
    parser.add_argument('--performance-concurrent', type=int, default=10,
                       help='Concurrent requests for performance test')
    parser.add_argument('--verbose', '-v', action='store_true', help='Verbose logging')
    
    args = parser.parse_args()
    
    if args.verbose:
        logging.getLogger().setLevel(logging.DEBUG)
    
    try:
        async with KEDAMCPAPITester(args.base_url, args.auth_token) as tester:
            
            if args.performance_test:
                # Run performance test
                logger.info(f"Running performance test on {args.performance_test}")
                perf_results = await tester.performance_test(
                    args.performance_test,
                    args.performance_concurrent,
                    args.performance_requests
                )
                
                # Export performance results
                perf_filename = f"{Path(args.output_dir) / 'performance_test_results.json'}"
                with open(perf_filename, 'w') as f:
                    json.dump(perf_results, f, indent=2)
                
                # Print performance summary
                print("\n" + "="*80)
                print("PERFORMANCE TEST RESULTS")
                print("="*80)
                print(f"Endpoint: {perf_results['endpoint']}")
                print(f"Total Requests: {perf_results['total_requests']}")
                print(f"Successful: {perf_results['successful_requests']}")
                print(f"Success Rate: {perf_results['success_rate']:.1%}")
                print(f"Requests/sec: {perf_results['requests_per_second']:.1f}")
                print(f"Avg Response Time: {perf_results.get('avg_response_time', 0):.3f}s")
                print(f"P95 Response Time: {perf_results.get('p95_response_time', 0):.3f}s")
                print(f"P99 Response Time: {perf_results.get('p99_response_time', 0):.3f}s")
                print("="*80)
                
            else:
                # Run full API test suite
                logger.info("Running comprehensive API integration tests")
                session = await tester.test_all_endpoints(args.concurrent_limit)
                
                # Export results
                results_file = tester.export_results(session, 
                    str(Path(args.output_dir) / f"{session.session_id}_results.json"))
                
                # Print summary
                print("\n" + "="*80)
                print("KEDA MCP API INTEGRATION TEST SUMMARY")
                print("="*80)
                print(f"Session ID: {session.session_id}")
                print(f"Base URL: {session.base_url}")
                print(f"Duration: {session.summary['duration']:.1f} seconds")
                print(f"Total Endpoints: {session.summary['total_endpoints']}")
                print(f"Successful: {session.summary['successful_endpoints']}")
                print(f"Failed: {session.summary['failed_endpoints']}")
                print(f"Success Rate: {session.summary['success_rate']:.1%}")
                print(f"Avg Response Time: {session.summary['avg_response_time']:.3f}s")
                print(f"Data Transferred: {session.summary['total_data_transferred']} bytes")
                
                # Category breakdown
                print(f"\nCATEGORY BREAKDOWN:")
                print("-" * 40)
                for category, stats in session.summary['category_breakdown'].items():
                    print(f"{category:20} {stats['successful']:3}/{stats['total']:3} "
                          f"({stats['success_rate']:.1%})")
                
                # Status code distribution
                print(f"\nSTATUS CODE DISTRIBUTION:")
                print("-" * 40)
                for code, count in session.summary['status_code_distribution'].items():
                    print(f"HTTP {code:3} {count:3} responses")
                
                # Failed endpoints
                failed_endpoints = [r for r in session.results if not r.success]
                if failed_endpoints:
                    print(f"\nFAILED ENDPOINTS:")
                    print("-" * 40)
                    for result in failed_endpoints[:10]:  # Show first 10 failures
                        print(f"{result.endpoint.method:4} {result.endpoint.path:30} "
                              f"Status: {result.status_code} Error: {result.error_message}")
                
                print(f"\nResults exported to: {results_file}")
                print("="*80)
                
                # Exit with error if any tests failed
                if session.summary['failed_endpoints'] > 0:
                    sys.exit(1)
    
    except Exception as e:
        logger.error(f"API integration test failed: {e}")
        sys.exit(1)

if __name__ == "__main__":
    asyncio.run(main())