/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 *
 */

//! `internal/api/apierr`'s tests.

use http_body_util::BodyExt as _;
use runhold_protocol::wire::{ActionStatus, ErrorPayload};

use super::*;
use crate::auth::tests::capture_logs;

/// The status, the `Content-Type` and the body of `response`.
pub(crate) async fn parts(response: Response) -> (StatusCode, http::HeaderMap, String) {
    let (head, body) = response.into_parts();
    let bytes = body.collect().await.expect("a body").to_bytes();
    (
        head.status,
        head.headers,
        String::from_utf8(bytes.to_vec()).expect("UTF-8"),
    )
}

/// The `code` of an error body.
pub(crate) fn code_of(body: &str) -> String {
    let value: serde_json::Value = serde_json::from_str(body).expect("a JSON body");
    value["code"].as_str().unwrap_or_default().to_owned()
}

/// Go: `TestWriteNotFound`
#[tokio::test]
async fn not_found_is_the_error_envelope() {
    let (status, headers, body) = parts(not_found()).await;
    assert_eq!(status, StatusCode::NOT_FOUND);
    assert_eq!(headers[CONTENT_TYPE], CONTENT_TYPE_JSON);
    assert_eq!(
        body,
        "{\"code\":\"not_found\",\"message\":\"resource not found\"}\n"
    );
    assert_eq!(code_of(&body), "not_found");
}

/// Go: `TestIsNotFound`
#[test]
fn only_a_missing_row_is_not_found() {
    assert!(is_not_found(&sqlx::Error::RowNotFound));
    assert!(!is_not_found(&sqlx::Error::PoolClosed));
}

/// Go: `TestWriteInternal_RealFailureLogsAtError`
#[tokio::test]
async fn an_internal_failure_logs_at_error() {
    let (logs, _guard) = capture_logs();
    let (status, _, body) = parts(internal("list services", &"boom")).await;
    assert_eq!(status, StatusCode::INTERNAL_SERVER_ERROR);
    assert_eq!(code_of(&body), "internal_error");
    let text = logs.text();
    assert!(
        text.starts_with("ERROR") && text.contains("list services") && text.contains("err=boom"),
        "{text}"
    );
}

/// Go: `TestParsePagination_Defaults`
#[test]
fn pagination_defaults() {
    assert_eq!(parse_pagination(None), (100, 0));
    assert_eq!(parse_pagination(Some("limit=x&offset=-1")), (100, 0));
    assert_eq!(parse_pagination(Some("limit=0&offset=3")), (100, 3));
}

/// Go: `TestParsePagination_MaxLimit`
#[test]
fn pagination_caps_the_limit() {
    assert_eq!(parse_pagination(Some("limit=9999")).0, 500);
    assert_eq!(parse_pagination(Some("limit=%2B7")).0, 7);
}

/// Go: `TestPaginate`
#[test]
fn paginate_cuts_a_page() {
    let items = [1, 2, 3, 4, 5];
    assert_eq!(paginate(&items, 2, 2), &[3, 4]);
    assert!(paginate(&items, 10, 5).is_empty());
    assert_eq!(paginate(&items, 4, 5), &[5]);
}

/// Go: `TestRespondPage`
#[tokio::test]
async fn respond_page_maps_only_the_page() {
    let rows = [1, 2, 3, 4, 5];
    for (query, want) in [
        (
            Some("limit=2&offset=1"),
            "{\"items\":[\"4\",\"6\"],\"total\":5}\n",
        ),
        (Some("offset=10"), "{\"items\":[],\"total\":5}\n"),
        (
            None,
            "{\"items\":[\"2\",\"4\",\"6\",\"8\",\"10\"],\"total\":5}\n",
        ),
    ] {
        let response = respond_page(query, "encode items", &rows, |row| (row * 2).to_string());
        let (status, headers, body) = parts(response).await;
        assert_eq!(status, StatusCode::OK);
        assert_eq!(headers[CONTENT_TYPE], CONTENT_TYPE_JSON);
        assert_eq!(body, want, "{query:?}");
    }
}

/// Go: `TestWriteAccepted`
#[tokio::test]
async fn accepted_points_at_the_audit_event() {
    let (status, headers, body) = parts(accepted(
        "op-1",
        &serde_json::json!({"operationId": "op-1"}),
    ))
    .await;
    assert_eq!(status, StatusCode::ACCEPTED);
    assert_eq!(headers[LOCATION], "/api/audit/op-1");
    assert_eq!(headers[CONTENT_TYPE], CONTENT_TYPE_JSON);
    assert_eq!(body, "{\"operationId\":\"op-1\"}");
}

/// Go: `TestWriteActionFailure_Status`
#[tokio::test]
async fn an_action_failure_keeps_the_agents_code() {
    let failure = |code: ErrorCode, message: &str| ActionResultPayload {
        status: ActionStatus::Failure,
        error: Some(ErrorPayload {
            code,
            message: message.to_owned(),
        }),
        ..ActionResultPayload::default()
    };
    for (name, result, want_status, want_code) in [
        (
            "service update refused",
            failure(ErrorCode::ServiceUpdateUnsupported, "redeploy the service"),
            StatusCode::CONFLICT,
            "service_update_unsupported",
        ),
        (
            "any other agent failure",
            failure(ErrorCode::Internal, "boom"),
            StatusCode::INTERNAL_SERVER_ERROR,
            "internal",
        ),
        (
            "a failure with no detail",
            ActionResultPayload {
                status: ActionStatus::Failure,
                ..ActionResultPayload::default()
            },
            StatusCode::INTERNAL_SERVER_ERROR,
            CODE_ACTION_FAILED,
        ),
    ] {
        let (status, _, body) = parts(action_failure(&result)).await;
        assert_eq!(status, want_status, "{name}");
        assert_eq!(code_of(&body), want_code, "{name}");
    }
}

/// The outcomes phase 0 added, as `WriteDispatchError` writes them.
#[tokio::test]
async fn the_dispatch_outcomes_keep_gos_answers() {
    let (status, headers, body) = parts(shutting_down()).await;
    assert_eq!(status, StatusCode::SERVICE_UNAVAILABLE);
    assert_eq!(headers[RETRY_AFTER], "5");
    assert_eq!(code_of(&body), CODE_SHUTTING_DOWN);

    let (status, _, body) = parts(agent_disconnected(Some("op-7"))).await;
    assert_eq!(status, StatusCode::BAD_GATEWAY);
    assert_eq!(
        body,
        "{\"code\":\"agent_disconnected\",\"message\":\"agent disconnected before replying; \
         the action may have taken effect (operation op-7)\"}\n"
    );
    let (_, _, body) = parts(agent_disconnected(None)).await;
    assert!(
        body.contains("\"agent disconnected before replying\""),
        "{body}"
    );

    let (status, _, body) = parts(incomplete_record("op-8")).await;
    assert_eq!(status, StatusCode::MULTI_STATUS);
    assert!(
        body.starts_with("{\"operationId\":\"op-8\",\"mutationPerformed\":true,\"code\":\"audit_record_incomplete\""),
        "{body}"
    );

    let (status, headers, body) = parts(action_accepted("op-9", "restart requested")).await;
    assert_eq!(status, StatusCode::ACCEPTED);
    assert_eq!(headers[LOCATION], "/api/audit/op-9");
    assert_eq!(
        body,
        "{\"operationId\":\"op-9\",\"status\":\"accepted\",\"message\":\"restart requested\"}"
    );
}

/// Go's encoder escapes HTML characters, as the console's error texts may carry them.
#[tokio::test]
async fn the_envelope_escapes_as_go_does() {
    let (_, _, body) = parts(error(StatusCode::BAD_REQUEST, "bad", "<a & b>")).await;
    assert_eq!(
        body,
        "{\"code\":\"bad\",\"message\":\"\\u003ca \\u0026 b\\u003e\"}\n"
    );
}

/// `url.Values.Get`: the first value, `+` and escapes decoded, a malformed pair skipped.
#[test]
fn query_values_read_as_go_reads_them() {
    assert_eq!(query_value(Some("a=1&a=2"), "a").as_deref(), Some("1"));
    assert_eq!(query_value(Some("a=x+y%21"), "a").as_deref(), Some("x y!"));
    assert_eq!(query_value(Some("a=%zz&a=2"), "a").as_deref(), Some("2"));
    assert_eq!(query_value(Some("a=1;b=2&a=3"), "a").as_deref(), Some("3"));
    assert_eq!(query_value(Some("a"), "a").as_deref(), Some(""));
    assert_eq!(query_value(Some("b=1"), "a"), None);
    assert_eq!(query_value(None, "a"), None);
    assert_eq!(agent_id_param(Some("agent_id=a1&agentId=a2")), "a2");
    assert_eq!(agent_id_param(Some("agentId=&agent_id=a1")), "a1");
}

/// Go: `TestWriteDispatchError_DefaultBranchNamesTheAction`
#[tokio::test]
async fn a_dispatch_failure_names_the_action() {
    let (logs, _guard) = capture_logs();
    let failure = crate::dispatcher::DispatchError::Store("boom".to_owned());
    let (status, _, _) = parts(dispatch_error("dispatch container.restart", &failure)).await;
    assert_eq!(status, StatusCode::INTERNAL_SERVER_ERROR);
    let text = logs.text();
    assert_eq!(
        text.lines().count(),
        1,
        "want one line naming the dispatch: {text}"
    );
    assert!(text.contains("dispatch container.restart"), "{text}");
}

/// Go: `TestWriteDispatchError_RecognizedOutcomeIsNotAFailure`
#[tokio::test]
async fn a_recognized_dispatch_outcome_is_not_a_failure() {
    let (logs, _guard) = capture_logs();
    let busy = crate::dispatcher::DispatchError::TargetBusy { holder: None };
    let (status, _, body) = parts(dispatch_error("dispatch container.restart", &busy)).await;
    assert_eq!(status, StatusCode::CONFLICT);
    assert_eq!(code_of(&body), CODE_TARGET_BUSY);
    assert_eq!(logs.text(), "", "a busy target is not a controller failure");
}

/// The status and code of every outcome the dispatcher decides (`WriteDispatchError`'s cases).
#[tokio::test]
async fn each_dispatch_outcome_has_its_answer() {
    use crate::dispatcher::DispatchError;
    let cases = [
        (
            DispatchError::AgentTimeout,
            StatusCode::GATEWAY_TIMEOUT,
            CODE_TIMEOUT,
        ),
        (
            DispatchError::TargetQuarantined {
                operation_id: "op-1".to_owned(),
                reason: "indeterminate_outcome".to_owned(),
            },
            StatusCode::CONFLICT,
            CODE_TARGET_QUARANTINED,
        ),
        (
            DispatchError::AuditIncomplete {
                operation_id: "op-2".to_owned(),
                answer: None,
            },
            StatusCode::MULTI_STATUS,
            CODE_AUDIT_RECORD_INCOMPLETE,
        ),
        (
            DispatchError::AgentDisconnected {
                operation_id: Some("op-3".to_owned()),
            },
            StatusCode::BAD_GATEWAY,
            CODE_AGENT_DISCONNECTED,
        ),
        (
            DispatchError::ShuttingDown,
            StatusCode::SERVICE_UNAVAILABLE,
            CODE_SHUTTING_DOWN,
        ),
        (
            DispatchError::NotSent,
            StatusCode::SERVICE_UNAVAILABLE,
            CODE_SHUTTING_DOWN,
        ),
        (
            DispatchError::NotSentUnreleased {
                operation_id: "op-4".to_owned(),
            },
            StatusCode::SERVICE_UNAVAILABLE,
            CODE_SHUTTING_DOWN,
        ),
        // Sent, then cut off: it may have taken effect, so it is never "safe to retry".
        (
            DispatchError::HandedOff {
                operation_id: "op-5".to_owned(),
            },
            StatusCode::BAD_GATEWAY,
            CODE_AGENT_DISCONNECTED,
        ),
        (
            DispatchError::Abandoned {
                operation_id: "op-6".to_owned(),
            },
            StatusCode::BAD_GATEWAY,
            CODE_AGENT_DISCONNECTED,
        ),
    ];
    for (error, want_status, want_code) in cases {
        let (status, headers, body) = parts(dispatch_error("dispatch", &error)).await;
        assert_eq!(status, want_status, "{error}");
        assert_eq!(code_of(&body), want_code, "{error}");
        if want_status == StatusCode::SERVICE_UNAVAILABLE {
            assert_eq!(headers[RETRY_AFTER], "5");
        }
    }
}
