"""Community reports, expiration, and local or DynamoDB persistence."""

from __future__ import annotations

import sqlite3
from collections.abc import Callable, Iterator
from contextlib import closing, contextmanager
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta
from decimal import Decimal
from pathlib import Path
from threading import Lock
from typing import Any, Protocol, cast
from uuid import UUID, uuid4

from boto3.dynamodb.types import TypeDeserializer, TypeSerializer
from botocore.exceptions import BotoCoreError, ClientError

from backend.app.core.dynamic import CommunityReport, HazardCategory
from backend.app.core.geo import haversine_m
from backend.app.graph import DEFAULT_MAX_SNAP_DISTANCE_M, OutOfBoundsError, PedestrianGraph

REPORT_LIFETIME = timedelta(days=7)
MAX_DESCRIPTION_LENGTH = 500
MAX_SEARCH_RADIUS_M = 2_000.0
DEFAULT_REPORT_INFLUENCE_RADIUS_M = 25.0


class ReportStorageError(RuntimeError):
    """The repository could not complete a read or write."""


class ReportsRepository(Protocol):
    def save(self, report: CommunityReport) -> None: ...
    def active(self, now: datetime) -> list[CommunityReport]: ...


def _from_record(record: Any) -> CommunityReport:
    return CommunityReport(
        report_id=UUID(record["report_id"]),
        category=cast(HazardCategory, record["category"]),
        severity=int(record["severity"]),
        lat=float(record["lat"]),
        lng=float(record["lng"]),
        description=record["description"],
        reported_at=datetime.fromtimestamp(int(record["reported_at"]), UTC),
        expires_at=datetime.fromtimestamp(int(record["expires_at"]), UTC),
    )


class InMemoryReportsRepository:
    def __init__(self) -> None:
        self._reports: dict[UUID, CommunityReport] = {}
        self._lock = Lock()

    def save(self, report: CommunityReport) -> None:
        with self._lock:
            if report.report_id in self._reports:
                raise ReportStorageError("Report ID already exists.")
            self._reports[report.report_id] = report

    def active(self, now: datetime) -> list[CommunityReport]:
        with self._lock:
            return [report for report in self._reports.values() if report.expires_at > now]


class SQLiteReportsRepository:
    def __init__(self, path: str | Path) -> None:
        self._path = Path(path)
        self._initialized = False
        self._init_lock = Lock()

    @contextmanager
    def _connection(self) -> Iterator[sqlite3.Connection]:
        try:
            if not self._initialized:
                self._path.parent.mkdir(parents=True, exist_ok=True)
            with closing(sqlite3.connect(self._path, timeout=2.0)) as connection:
                connection.row_factory = sqlite3.Row
                with self._init_lock:
                    if not self._initialized:
                        connection.executescript(
                            """
                            CREATE TABLE IF NOT EXISTS reports (
                                report_id TEXT PRIMARY KEY,
                                category TEXT NOT NULL,
                                severity INTEGER NOT NULL CHECK (severity BETWEEN 1 AND 5),
                                lat REAL NOT NULL,
                                lng REAL NOT NULL,
                                description TEXT NOT NULL,
                                reported_at INTEGER NOT NULL,
                                expires_at INTEGER NOT NULL
                            );
                            CREATE INDEX IF NOT EXISTS reports_by_expiry ON reports (expires_at);
                            """
                        )
                        self._initialized = True
                with connection:
                    yield connection
        except (sqlite3.Error, OSError, ValueError, OverflowError) as exc:
            raise ReportStorageError("SQLite report storage failed.") from exc

    def save(self, report: CommunityReport) -> None:
        with self._connection() as connection:
            connection.execute(
                """
                INSERT INTO reports
                    (report_id, category, severity, lat, lng, description, reported_at, expires_at)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?)
                """,
                (
                    str(report.report_id), report.category, report.severity, report.lat, report.lng,
                    report.description, int(report.reported_at.timestamp()),
                    int(report.expires_at.timestamp()),
                ),
            )

    def active(self, now: datetime) -> list[CommunityReport]:
        with self._connection() as connection:
            rows = connection.execute(
                "SELECT * FROM reports WHERE expires_at > ?", (now.timestamp(),)
            )
            return [_from_record(row) for row in rows]


class DynamoDBReportsRepository:
    """Bounded pilot scan with explicit expiry filtering and pagination."""

    def __init__(
        self, client: Any, table_name: str, *, page_size: int = 250, max_pages: int = 40
    ) -> None:
        self._client = client
        self._table = table_name
        self._page_size = page_size
        self._max_pages = max_pages

    def save(self, report: CommunityReport) -> None:
        record = {
            "report_id": str(report.report_id),
            "category": report.category,
            "severity": report.severity,
            "lat": Decimal(str(report.lat)),
            "lng": Decimal(str(report.lng)),
            "description": report.description,
            "reported_at": int(report.reported_at.timestamp()),
            "expires_at": int(report.expires_at.timestamp()),
        }
        serializer = TypeSerializer()
        try:
            self._client.put_item(
                TableName=self._table,
                Item={name: serializer.serialize(value) for name, value in record.items()},
                ConditionExpression="attribute_not_exists(report_id)",
            )
        except (BotoCoreError, ClientError) as exc:
            raise ReportStorageError("DynamoDB report write failed.") from exc

    def active(self, now: datetime) -> list[CommunityReport]:
        params: dict[str, Any] = {
            "TableName": self._table,
            "Limit": self._page_size,
            "ConsistentRead": True,
            "FilterExpression": "#expiry > :now",
            "ExpressionAttributeNames": {"#expiry": "expires_at"},
            "ExpressionAttributeValues": {":now": {"N": str(int(now.timestamp()))}},
        }
        reports = []
        deserializer = TypeDeserializer()
        try:
            for _ in range(self._max_pages):
                page = self._client.scan(**params)
                for item in page.get("Items", []):
                    record = {name: deserializer.deserialize(value) for name, value in item.items()}
                    report = _from_record(record)
                    if report.expires_at > now:
                        reports.append(report)
                last_key = page.get("LastEvaluatedKey")
                if not last_key:
                    return reports
                params["ExclusiveStartKey"] = last_key
        except (BotoCoreError, ClientError, KeyError, TypeError, ValueError, OverflowError) as exc:
            raise ReportStorageError("DynamoDB report read failed.") from exc
        raise ReportStorageError("DynamoDB report scan exceeded the pilot page limit.")


@dataclass(frozen=True, slots=True)
class NearbyReport:
    report: CommunityReport
    distance_m: float


class ReportsService:
    def __init__(
        self,
        graph: PedestrianGraph,
        repository: ReportsRepository,
        *,
        clock: Callable[[], datetime] = lambda: datetime.now(UTC),
    ) -> None:
        self._graph = graph
        self._repository = repository
        self.clock = clock

    def create(
        self, category: HazardCategory, severity: int, lat: float, lng: float, description: str,
        *, graph: PedestrianGraph | None = None, max_distance_m: float = DEFAULT_MAX_SNAP_DISTANCE_M,
    ) -> CommunityReport:
        active_graph = graph or self._graph
        south, west, north, east = active_graph.bounds
        if not (south <= lat <= north and west <= lng <= east):
            raise OutOfBoundsError("Report coordinates are outside the walking coverage area.")
        active_graph.nearest_node(lat, lng, max_distance_m=max_distance_m)
        now = self.clock().astimezone(UTC).replace(microsecond=0)
        report = CommunityReport(
            uuid4(), category, severity, lat, lng, description, now, now + REPORT_LIFETIME
        )
        self._repository.save(report)
        return report

    def active(self) -> list[CommunityReport]:
        return self._repository.active(self.clock())

    def nearby(self, lat: float, lng: float, radius_m: float) -> list[NearbyReport]:
        reports = self.active()
        now = self.clock()
        results = []
        for report in reports:
            if report.expires_at > now:
                distance = haversine_m(lat, lng, report.lat, report.lng)
                if distance <= radius_m:
                    results.append(NearbyReport(report, distance))
        return sorted(results, key=lambda item: (item.distance_m, item.report.report_id))
