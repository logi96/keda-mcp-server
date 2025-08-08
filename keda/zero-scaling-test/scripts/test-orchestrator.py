#!/usr/bin/env python3
"""
KEDA Test Orchestrator
======================

Automated test execution framework for comprehensive KEDA zero scaling validation.
Orchestrates multiple test types, manages test environments, and provides
unified reporting across all testing scenarios.

Features:
- Automated test sequence execution
- Environment setup and teardown
- Test dependency management
- Parallel test execution
- Comprehensive result aggregation
- Test environment validation
- Failure recovery and retry logic
- Integration with monitoring and benchmarking tools
"""

import asyncio
import json
import argparse
import logging
import time
import subprocess
import sys
import os
from datetime import datetime, timedelta
from dataclasses import dataclass, asdict, field
from typing import Dict, List, Optional, Any, Tuple
from pathlib import Path
import threading
import signal
from concurrent.futures import ThreadPoolExecutor, as_completed
from enum import Enum
import yaml

# Configure logging
logging.basicConfig(
    level=logging.INFO,
    format='%(asctime)s - %(name)s - %(levelname)s - %(message)s'
)
logger = logging.getLogger(__name__)

class TestStatus(Enum):
    """Test execution status"""
    PENDING = "pending"
    RUNNING = "running"
    PASSED = "passed"
    FAILED = "failed"
    SKIPPED = "skipped"
    TIMEOUT = "timeout"

class TestType(Enum):
    """Test type enumeration"""
    TRAFFIC_PATTERN = "traffic_pattern"
    PERFORMANCE_BENCHMARK = "performance_benchmark"
    SCALING_MONITOR = "scaling_monitor"
    CHAOS_TEST = "chaos_test"
    INTEGRATION_TEST = "integration_test"

@dataclass
class TestCase:
    """Individual test case configuration"""
    name: str
    test_type: TestType
    command: str
    arguments: List[str]
    timeout: int = 300  # 5 minutes default
    retry_count: int = 1
    dependencies: List[str] = field(default_factory=list)
    environment: Dict[str, str] = field(default_factory=dict)
    expected_exit_code: int = 0
    parallel_safe: bool = True
    cleanup_command: Optional[str] = None

@dataclass
class TestResult:
    """Test execution result"""
    test_case: TestCase
    status: TestStatus
    start_time: datetime
    end_time: Optional[datetime] = None
    duration: float = 0.0
    exit_code: int = 0
    stdout: str = ""
    stderr: str = ""
    metrics: Dict[str, Any] = field(default_factory=dict)
    error_message: Optional[str] = None
    retry_attempts: int = 0

@dataclass
class TestSuite:
    """Complete test suite configuration"""
    name: str
    description: str
    test_cases: List[TestCase]
    setup_commands: List[str] = field(default_factory=list)
    teardown_commands: List[str] = field(default_factory=list)
    parallel_execution: bool = False
    max_parallel_tests: int = 3
    timeout: int = 1800  # 30 minutes default

@dataclass
class TestSession:
    """Test session execution context"""
    session_id: str
    start_time: datetime
    test_suite: TestSuite
    namespace: str
    configuration: Dict[str, Any]
    results: List[TestResult] = field(default_factory=list)
    end_time: Optional[datetime] = None
    summary: Dict[str, Any] = field(default_factory=dict)
    artifacts: List[str] = field(default_factory=list)

class KubernetesValidator:
    """Validate Kubernetes environment for testing"""
    
    def __init__(self, namespace: str):
        self.namespace = namespace
    
    def validate_environment(self) -> Tuple[bool, List[str]]:
        """Validate that the test environment is ready"""
        issues = []
        
        try:
            # Check kubectl connectivity
            result = subprocess.run(['kubectl', 'cluster-info'], 
                                  capture_output=True, text=True, timeout=10)
            if result.returncode != 0:
                issues.append("Cannot connect to Kubernetes cluster")
            
            # Check namespace exists
            result = subprocess.run(['kubectl', 'get', 'namespace', self.namespace], 
                                  capture_output=True, text=True, timeout=10)
            if result.returncode != 0:
                issues.append(f"Namespace {self.namespace} does not exist")
            
            # Check required deployments
            required_deployments = [
                'persistent-app-a', 'persistent-app-b',
                'zero-app-c', 'zero-app-d', 'zero-app-e'
            ]
            
            for deployment in required_deployments:
                result = subprocess.run([
                    'kubectl', 'get', 'deployment', deployment, 
                    '-n', self.namespace
                ], capture_output=True, text=True, timeout=10)
                
                if result.returncode != 0:
                    issues.append(f"Required deployment {deployment} not found")
            
            # Check KEDA installation
            result = subprocess.run([
                'kubectl', 'get', 'crd', 'scaledobjects.keda.sh'
            ], capture_output=True, text=True, timeout=10)
            
            if result.returncode != 0:
                issues.append("KEDA CRDs not found - KEDA may not be installed")
            
            # Check services
            required_services = [
                'persistent-app-a-service', 'persistent-app-b-service',
                'zero-app-c-service', 'zero-app-d-service', 'zero-app-e-service'
            ]
            
            for service in required_services:
                result = subprocess.run([
                    'kubectl', 'get', 'service', service, 
                    '-n', self.namespace
                ], capture_output=True, text=True, timeout=10)
                
                if result.returncode != 0:
                    issues.append(f"Required service {service} not found")
            
        except subprocess.TimeoutExpired:
            issues.append("Timeout validating Kubernetes environment")
        except Exception as e:
            issues.append(f"Error validating environment: {e}")
        
        return len(issues) == 0, issues
    
    def setup_test_environment(self) -> bool:
        """Setup test environment if needed"""
        try:
            # Ensure namespace exists
            subprocess.run([
                'kubectl', 'create', 'namespace', self.namespace, '--dry-run=client', '-o', 'yaml'
            ], check=True, capture_output=True)
            
            # Apply any required test configurations
            # This could include KEDA ScaledObjects, etc.
            
            return True
            
        except subprocess.CalledProcessError as e:
            logger.error(f"Failed to setup test environment: {e}")
            return False
    
    def cleanup_test_environment(self) -> bool:
        """Cleanup test environment"""
        try:
            # Clean up any test resources
            subprocess.run([
                'kubectl', 'delete', 'pods', '-l', 'app=traffic-generator',
                '-n', self.namespace, '--ignore-not-found=true'
            ], check=True, capture_output=True)
            
            return True
            
        except subprocess.CalledProcessError as e:
            logger.error(f"Failed to cleanup test environment: {e}")
            return False

class TestExecutor:
    """Execute individual test cases"""
    
    def __init__(self, namespace: str, output_dir: str = "."):
        self.namespace = namespace
        self.output_dir = Path(output_dir)
        self.output_dir.mkdir(exist_ok=True)
    
    async def execute_test_case(self, test_case: TestCase, session_id: str) -> TestResult:
        """Execute a single test case"""
        logger.info(f"Starting test case: {test_case.name}")
        
        result = TestResult(
            test_case=test_case,
            status=TestStatus.RUNNING,
            start_time=datetime.now()
        )
        
        try:
            # Prepare environment
            env = os.environ.copy()
            env.update(test_case.environment)
            env['NAMESPACE'] = self.namespace
            env['SESSION_ID'] = session_id
            
            # Build command
            full_command = [test_case.command] + test_case.arguments
            
            # Execute with timeout
            process = await asyncio.create_subprocess_exec(
                *full_command,
                stdout=asyncio.subprocess.PIPE,
                stderr=asyncio.subprocess.PIPE,
                env=env,
                cwd=self.output_dir
            )
            
            try:
                stdout, stderr = await asyncio.wait_for(
                    process.communicate(),
                    timeout=test_case.timeout
                )
                
                result.end_time = datetime.now()
                result.duration = (result.end_time - result.start_time).total_seconds()
                result.exit_code = process.returncode
                result.stdout = stdout.decode('utf-8', errors='replace')
                result.stderr = stderr.decode('utf-8', errors='replace')
                
                # Determine status
                if result.exit_code == test_case.expected_exit_code:
                    result.status = TestStatus.PASSED
                    logger.info(f"Test case {test_case.name} PASSED ({result.duration:.1f}s)")
                else:
                    result.status = TestStatus.FAILED
                    result.error_message = f"Exit code {result.exit_code}, expected {test_case.expected_exit_code}"
                    logger.error(f"Test case {test_case.name} FAILED: {result.error_message}")
                
            except asyncio.TimeoutError:
                process.kill()
                await process.wait()
                
                result.end_time = datetime.now()
                result.duration = test_case.timeout
                result.status = TestStatus.TIMEOUT
                result.error_message = f"Test timed out after {test_case.timeout} seconds"
                logger.error(f"Test case {test_case.name} TIMEOUT")
                
        except Exception as e:
            result.end_time = datetime.now()
            result.duration = (result.end_time - result.start_time).total_seconds()
            result.status = TestStatus.FAILED
            result.error_message = str(e)
            logger.error(f"Test case {test_case.name} FAILED: {e}")
        
        # Cleanup if specified
        if test_case.cleanup_command:
            await self._run_cleanup(test_case.cleanup_command, env)
        
        return result
    
    async def _run_cleanup(self, cleanup_command: str, env: Dict[str, str]):
        """Run cleanup command"""
        try:
            process = await asyncio.create_subprocess_shell(
                cleanup_command,
                stdout=asyncio.subprocess.PIPE,
                stderr=asyncio.subprocess.PIPE,
                env=env
            )
            
            await asyncio.wait_for(process.communicate(), timeout=60)
            logger.debug(f"Cleanup completed: {cleanup_command}")
            
        except Exception as e:
            logger.warning(f"Cleanup failed: {e}")

class TestOrchestrator:
    """Main test orchestration engine"""
    
    def __init__(self, namespace: str = "default", output_dir: str = "."):
        self.namespace = namespace
        self.output_dir = Path(output_dir)
        self.output_dir.mkdir(exist_ok=True)
        
        self.validator = KubernetesValidator(namespace)
        self.executor = TestExecutor(namespace, str(self.output_dir))
        
        # Built-in test suites
        self.test_suites = self._create_builtin_test_suites()
    
    def _create_builtin_test_suites(self) -> Dict[str, TestSuite]:
        """Create built-in test suites"""
        script_dir = Path(__file__).parent
        
        return {
            'quick': TestSuite(
                name='quick_validation',
                description='Quick validation of KEDA zero scaling',
                test_cases=[
                    TestCase(
                        name='baseline_traffic',
                        test_type=TestType.TRAFFIC_PATTERN,
                        command='python3',
                        arguments=[str(script_dir / 'advanced-traffic-generator.py'), 
                                 '--pattern', 'baseline_persistent', '--duration', '60'],
                        timeout=120
                    ),
                    TestCase(
                        name='zero_scaling_basic',
                        test_type=TestType.TRAFFIC_PATTERN,
                        command='python3',
                        arguments=[str(script_dir / 'advanced-traffic-generator.py'), 
                                 '--pattern', 'traffic1_chain', '--duration', '90'],
                        timeout=150
                    )
                ]
            ),
            
            'comprehensive': TestSuite(
                name='comprehensive_validation',
                description='Comprehensive KEDA zero scaling validation',
                test_cases=[
                    TestCase(
                        name='environment_check',
                        test_type=TestType.INTEGRATION_TEST,
                        command='kubectl',
                        arguments=['get', 'pods', '-n', 'default'],
                        timeout=30
                    ),
                    TestCase(
                        name='baseline_performance',
                        test_type=TestType.PERFORMANCE_BENCHMARK,
                        command='python3',
                        arguments=[str(script_dir / 'performance-benchmarker.py'),
                                 '--patterns', 'baseline', '--namespace', 'default'],
                        timeout=300
                    ),
                    TestCase(
                        name='zero_scaling_performance',
                        test_type=TestType.PERFORMANCE_BENCHMARK,
                        command='python3',
                        arguments=[str(script_dir / 'performance-benchmarker.py'),
                                 '--patterns', 'zero_scaling', '--namespace', 'default'],
                        timeout=600
                    ),
                    TestCase(
                        name='traffic_pattern_validation',
                        test_type=TestType.TRAFFIC_PATTERN,
                        command='python3',
                        arguments=[str(script_dir / 'advanced-traffic-generator.py'),
                                 '--pattern', 'all', '--duration', '120'],
                        timeout=300
                    ),
                    TestCase(
                        name='scaling_monitoring',
                        test_type=TestType.SCALING_MONITOR,
                        command='python3',
                        arguments=[str(script_dir / 'keda-monitor.py'),
                                 '--duration', '180', '--namespace', 'default'],
                        timeout=200,
                        parallel_safe=False  # Don't run in parallel with load tests
                    )
                ],
                parallel_execution=True,
                max_parallel_tests=2
            ),
            
            'stress': TestSuite(
                name='stress_testing',
                description='Stress testing and performance limits',
                test_cases=[
                    TestCase(
                        name='stress_benchmark',
                        test_type=TestType.PERFORMANCE_BENCHMARK,
                        command='python3',
                        arguments=[str(script_dir / 'performance-benchmarker.py'),
                                 '--patterns', 'stress_test', '--namespace', 'default'],
                        timeout=900
                    ),
                    TestCase(
                        name='spike_test',
                        test_type=TestType.PERFORMANCE_BENCHMARK,
                        command='python3',
                        arguments=[str(script_dir / 'performance-benchmarker.py'),
                                 '--patterns', 'spike_test', '--namespace', 'default'],
                        timeout=400
                    ),
                    TestCase(
                        name='chaos_traffic',
                        test_type=TestType.CHAOS_TEST,
                        command='python3',
                        arguments=[str(script_dir / 'advanced-traffic-generator.py'),
                                 '--pattern', 'chaos_random', '--duration', '240', '--chaos'],
                        timeout=300
                    )
                ]
            )
        }
    
    async def execute_test_suite(self, suite_name: str, 
                               configuration: Dict[str, Any] = None) -> TestSession:
        """Execute a complete test suite"""
        if suite_name not in self.test_suites:
            raise ValueError(f"Unknown test suite: {suite_name}")
        
        test_suite = self.test_suites[suite_name]
        session_id = f"{suite_name}_{datetime.now().strftime('%Y%m%d_%H%M%S')}"
        
        logger.info(f"Starting test session: {session_id}")
        logger.info(f"Test suite: {test_suite.name} - {test_suite.description}")
        
        session = TestSession(
            session_id=session_id,
            start_time=datetime.now(),
            test_suite=test_suite,
            namespace=self.namespace,
            configuration=configuration or {}
        )
        
        try:
            # Validate environment
            env_valid, issues = self.validator.validate_environment()
            if not env_valid:
                logger.error(f"Environment validation failed: {issues}")
                for issue in issues:
                    logger.error(f"  - {issue}")
                
                # Try to setup environment
                if not self.validator.setup_test_environment():
                    raise RuntimeError("Failed to setup test environment")
            
            # Run setup commands
            for setup_cmd in test_suite.setup_commands:
                logger.info(f"Running setup: {setup_cmd}")
                await self._run_command(setup_cmd)
            
            # Execute test cases
            if test_suite.parallel_execution:
                session.results = await self._execute_parallel(test_suite, session_id)
            else:
                session.results = await self._execute_sequential(test_suite, session_id)
            
            # Run teardown commands
            for teardown_cmd in test_suite.teardown_commands:
                logger.info(f"Running teardown: {teardown_cmd}")
                await self._run_command(teardown_cmd)
            
        except Exception as e:
            logger.error(f"Test suite execution failed: {e}")
            
            # Create failed result for unexecuted tests
            for test_case in test_suite.test_cases:
                if not any(r.test_case.name == test_case.name for r in session.results):
                    session.results.append(TestResult(
                        test_case=test_case,
                        status=TestStatus.FAILED,
                        start_time=datetime.now(),
                        end_time=datetime.now(),
                        error_message=f"Suite execution failed: {e}"
                    ))
        
        finally:
            # Cleanup
            self.validator.cleanup_test_environment()
        
        session.end_time = datetime.now()
        session.summary = self._generate_session_summary(session)
        
        # Export results
        await self._export_session_results(session)
        
        logger.info(f"Test session completed: {session_id}")
        return session
    
    async def _execute_sequential(self, test_suite: TestSuite, session_id: str) -> List[TestResult]:
        """Execute test cases sequentially"""
        results = []
        
        for test_case in test_suite.test_cases:
            # Check dependencies
            if not self._check_dependencies(test_case, results):
                result = TestResult(
                    test_case=test_case,
                    status=TestStatus.SKIPPED,
                    start_time=datetime.now(),
                    end_time=datetime.now(),
                    error_message="Dependencies not met"
                )
                results.append(result)
                continue
            
            # Execute test case with retries
            result = await self._execute_with_retry(test_case, session_id)
            results.append(result)
            
            # Stop on critical failure
            if result.status == TestStatus.FAILED and test_case.name.startswith('environment_'):
                logger.error("Critical test failed, stopping execution")
                break
        
        return results
    
    async def _execute_parallel(self, test_suite: TestSuite, session_id: str) -> List[TestResult]:
        """Execute test cases in parallel where possible"""
        results = []
        parallel_tests = []
        sequential_tests = []
        
        # Separate parallel-safe and sequential tests
        for test_case in test_suite.test_cases:
            if test_case.parallel_safe:
                parallel_tests.append(test_case)
            else:
                sequential_tests.append(test_case)
        
        # Execute parallel tests
        if parallel_tests:
            semaphore = asyncio.Semaphore(test_suite.max_parallel_tests)
            
            async def run_with_semaphore(test_case):
                async with semaphore:
                    return await self._execute_with_retry(test_case, session_id)
            
            parallel_tasks = [run_with_semaphore(tc) for tc in parallel_tests]
            parallel_results = await asyncio.gather(*parallel_tasks, return_exceptions=True)
            
            # Handle exceptions
            for i, result in enumerate(parallel_results):
                if isinstance(result, Exception):
                    results.append(TestResult(
                        test_case=parallel_tests[i],
                        status=TestStatus.FAILED,
                        start_time=datetime.now(),
                        end_time=datetime.now(),
                        error_message=str(result)
                    ))
                else:
                    results.append(result)
        
        # Execute sequential tests
        for test_case in sequential_tests:
            if not self._check_dependencies(test_case, results):
                results.append(TestResult(
                    test_case=test_case,
                    status=TestStatus.SKIPPED,
                    start_time=datetime.now(),
                    end_time=datetime.now(),
                    error_message="Dependencies not met"
                ))
                continue
            
            result = await self._execute_with_retry(test_case, session_id)
            results.append(result)
        
        return results
    
    async def _execute_with_retry(self, test_case: TestCase, session_id: str) -> TestResult:
        """Execute test case with retry logic"""
        last_result = None
        
        for attempt in range(test_case.retry_count + 1):
            if attempt > 0:
                logger.info(f"Retrying test case {test_case.name} (attempt {attempt + 1})")
                await asyncio.sleep(10)  # Wait between retries
            
            result = await self.executor.execute_test_case(test_case, session_id)
            result.retry_attempts = attempt
            
            if result.status == TestStatus.PASSED:
                return result
            
            last_result = result
        
        return last_result
    
    def _check_dependencies(self, test_case: TestCase, completed_results: List[TestResult]) -> bool:
        """Check if test case dependencies are met"""
        if not test_case.dependencies:
            return True
        
        for dep in test_case.dependencies:
            dep_result = next((r for r in completed_results if r.test_case.name == dep), None)
            if not dep_result or dep_result.status != TestStatus.PASSED:
                return False
        
        return True
    
    async def _run_command(self, command: str) -> Tuple[int, str, str]:
        """Run a shell command"""
        process = await asyncio.create_subprocess_shell(
            command,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE
        )
        
        stdout, stderr = await process.communicate()
        return process.returncode, stdout.decode(), stderr.decode()
    
    def _generate_session_summary(self, session: TestSession) -> Dict[str, Any]:
        """Generate test session summary"""
        total_tests = len(session.results)
        passed = len([r for r in session.results if r.status == TestStatus.PASSED])
        failed = len([r for r in session.results if r.status == TestStatus.FAILED])
        skipped = len([r for r in session.results if r.status == TestStatus.SKIPPED])
        timeout = len([r for r in session.results if r.status == TestStatus.TIMEOUT])
        
        duration = (session.end_time - session.start_time) if session.end_time else timedelta(0)
        
        return {
            'session_id': session.session_id,
            'test_suite': session.test_suite.name,
            'namespace': session.namespace,
            'start_time': session.start_time.isoformat(),
            'end_time': session.end_time.isoformat() if session.end_time else None,
            'duration': duration.total_seconds(),
            'total_tests': total_tests,
            'passed': passed,
            'failed': failed,
            'skipped': skipped,
            'timeout': timeout,
            'success_rate': passed / total_tests if total_tests > 0 else 0,
            'test_results': {
                r.test_case.name: {
                    'status': r.status.value,
                    'duration': r.duration,
                    'retry_attempts': r.retry_attempts
                } for r in session.results
            }
        }
    
    async def _export_session_results(self, session: TestSession):
        """Export test session results"""
        # JSON export
        json_file = self.output_dir / f"{session.session_id}_results.json"
        export_data = {
            'session': asdict(session),
            'results': [asdict(r) for r in session.results]
        }
        
        with open(json_file, 'w') as f:
            json.dump(export_data, f, indent=2, default=str)
        
        session.artifacts.append(str(json_file))
        
        # HTML report
        html_file = await self._generate_html_report(session)
        session.artifacts.append(str(html_file))
        
        logger.info(f"Test results exported to {json_file}")
    
    async def _generate_html_report(self, session: TestSession) -> Path:
        """Generate HTML test report"""
        html_file = self.output_dir / f"{session.session_id}_report.html"
        
        html_content = f"""
<!DOCTYPE html>
<html>
<head>
    <title>KEDA Test Report - {session.session_id}</title>
    <style>
        body {{ font-family: Arial, sans-serif; margin: 20px; }}
        .header {{ background: #f0f0f0; padding: 20px; border-radius: 5px; }}
        .summary {{ display: flex; gap: 20px; margin: 20px 0; }}
        .metric {{ background: white; border: 1px solid #ddd; padding: 15px; border-radius: 5px; text-align: center; }}
        .test-result {{ margin: 10px 0; padding: 15px; border-radius: 5px; }}
        .passed {{ background: #d4edda; border-left: 5px solid #28a745; }}
        .failed {{ background: #f8d7da; border-left: 5px solid #dc3545; }}
        .skipped {{ background: #fff3cd; border-left: 5px solid #ffc107; }}
        .timeout {{ background: #e2e3e5; border-left: 5px solid #6c757d; }}
        .details {{ margin-top: 10px; font-size: 0.9em; color: #666; }}
        pre {{ background: #f8f9fa; padding: 10px; border-radius: 3px; overflow-x: auto; }}
    </style>
</head>
<body>
    <div class="header">
        <h1>KEDA Test Report</h1>
        <p><strong>Session ID:</strong> {session.session_id}</p>
        <p><strong>Test Suite:</strong> {session.test_suite.name}</p>
        <p><strong>Description:</strong> {session.test_suite.description}</p>
        <p><strong>Namespace:</strong> {session.namespace}</p>
        <p><strong>Duration:</strong> {session.summary.get('duration', 0):.1f} seconds</p>
    </div>
    
    <div class="summary">
        <div class="metric">
            <h3>{session.summary.get('total_tests', 0)}</h3>
            <p>Total Tests</p>
        </div>
        <div class="metric">
            <h3>{session.summary.get('passed', 0)}</h3>
            <p>Passed</p>
        </div>
        <div class="metric">
            <h3>{session.summary.get('failed', 0)}</h3>
            <p>Failed</p>
        </div>
        <div class="metric">
            <h3>{session.summary.get('success_rate', 0):.1%}</h3>
            <p>Success Rate</p>
        </div>
    </div>
    
    <h2>Test Results</h2>
"""
        
        for result in session.results:
            status_class = result.status.value.lower()
            html_content += f"""
    <div class="test-result {status_class}">
        <h3>{result.test_case.name} - {result.status.value.upper()}</h3>
        <div class="details">
            <p><strong>Duration:</strong> {result.duration:.2f} seconds</p>
            <p><strong>Type:</strong> {result.test_case.test_type.value}</p>
            {"<p><strong>Retry Attempts:</strong> " + str(result.retry_attempts) + "</p>" if result.retry_attempts > 0 else ""}
            {"<p><strong>Error:</strong> " + str(result.error_message) + "</p>" if result.error_message else ""}
        </div>
        {"<pre>" + result.stdout[:1000] + ("..." if len(result.stdout) > 1000 else "") + "</pre>" if result.stdout else ""}
    </div>
"""
        
        html_content += """
</body>
</html>
"""
        
        with open(html_file, 'w') as f:
            f.write(html_content)
        
        return html_file
    
    def load_custom_test_suite(self, config_file: str) -> TestSuite:
        """Load custom test suite from YAML file"""
        with open(config_file, 'r') as f:
            config = yaml.safe_load(f)
        
        test_cases = []
        for tc_config in config.get('test_cases', []):
            test_case = TestCase(
                name=tc_config['name'],
                test_type=TestType(tc_config.get('test_type', 'integration_test')),
                command=tc_config['command'],
                arguments=tc_config.get('arguments', []),
                timeout=tc_config.get('timeout', 300),
                retry_count=tc_config.get('retry_count', 1),
                dependencies=tc_config.get('dependencies', []),
                environment=tc_config.get('environment', {}),
                parallel_safe=tc_config.get('parallel_safe', True)
            )
            test_cases.append(test_case)
        
        return TestSuite(
            name=config['name'],
            description=config.get('description', ''),
            test_cases=test_cases,
            setup_commands=config.get('setup_commands', []),
            teardown_commands=config.get('teardown_commands', []),
            parallel_execution=config.get('parallel_execution', False),
            max_parallel_tests=config.get('max_parallel_tests', 3)
        )

async def main():
    """Main orchestrator execution"""
    parser = argparse.ArgumentParser(description='KEDA Test Orchestrator')
    parser.add_argument('--namespace', '-n', default='default', help='Kubernetes namespace')
    parser.add_argument('--suite', '-s', choices=['quick', 'comprehensive', 'stress'], 
                       default='quick', help='Test suite to run')
    parser.add_argument('--custom-suite', help='Path to custom test suite YAML file')
    parser.add_argument('--output-dir', default='.', help='Output directory for results')
    parser.add_argument('--list-suites', action='store_true', help='List available test suites')
    parser.add_argument('--validate-env', action='store_true', help='Only validate environment')
    parser.add_argument('--verbose', '-v', action='store_true', help='Verbose logging')
    
    args = parser.parse_args()
    
    if args.verbose:
        logging.getLogger().setLevel(logging.DEBUG)
    
    # Setup signal handler for graceful shutdown
    def signal_handler(sig, frame):
        logger.info("Received interrupt signal, shutting down...")
        sys.exit(0)
    
    signal.signal(signal.SIGINT, signal_handler)
    
    orchestrator = TestOrchestrator(args.namespace, args.output_dir)
    
    # List suites and exit
    if args.list_suites:
        print("Available test suites:")
        for name, suite in orchestrator.test_suites.items():
            print(f"  {name:15} - {suite.description}")
            print(f"                    Tests: {len(suite.test_cases)}")
        return
    
    # Validate environment only
    if args.validate_env:
        env_valid, issues = orchestrator.validator.validate_environment()
        if env_valid:
            print("✓ Environment validation passed")
            return
        else:
            print("✗ Environment validation failed:")
            for issue in issues:
                print(f"  - {issue}")
            sys.exit(1)
    
    try:
        # Load test suite
        if args.custom_suite:
            test_suite_name = Path(args.custom_suite).stem
            orchestrator.test_suites[test_suite_name] = orchestrator.load_custom_test_suite(args.custom_suite)
            suite_name = test_suite_name
        else:
            suite_name = args.suite
        
        # Execute test suite
        logger.info(f"Starting KEDA Test Orchestrator")
        logger.info(f"Suite: {suite_name}, Namespace: {args.namespace}")
        
        session = await orchestrator.execute_test_suite(suite_name)
        
        # Print summary
        print("\n" + "="*80)
        print("KEDA TEST ORCHESTRATION SUMMARY")
        print("="*80)
        print(f"Session ID: {session.session_id}")
        print(f"Test Suite: {session.test_suite.name}")
        print(f"Duration: {session.summary['duration']:.1f} seconds")
        print(f"Tests: {session.summary['total_tests']}")
        print(f"Passed: {session.summary['passed']}")
        print(f"Failed: {session.summary['failed']}")
        print(f"Skipped: {session.summary['skipped']}")
        print(f"Success Rate: {session.summary['success_rate']:.1%}")
        
        print(f"\nArtifacts:")
        for artifact in session.artifacts:
            print(f"  - {artifact}")
        
        # Show individual test results
        print(f"\nTest Results:")
        print("-" * 80)
        for result in session.results:
            status_icon = {"passed": "✓", "failed": "✗", "skipped": "⊘", "timeout": "⏱"}.get(result.status.value, "?")
            print(f"{status_icon} {result.test_case.name:30} {result.status.value:8} {result.duration:6.1f}s")
            if result.error_message:
                print(f"    Error: {result.error_message}")
        
        print("="*80)
        
        # Exit with appropriate code
        if session.summary['failed'] > 0:
            sys.exit(1)
        
    except Exception as e:
        logger.error(f"Test orchestration failed: {e}")
        sys.exit(1)

if __name__ == "__main__":
    asyncio.run(main())