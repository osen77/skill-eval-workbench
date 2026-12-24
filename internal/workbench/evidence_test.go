package workbench

import (
	"encoding/json"
	"testing"
)

func TestForensicBindingAndCalls(t *testing.T) {
	var m forensicManifest
	if err := json.Unmarshal([]byte(`{"manifest_version":"2.0-corrected","target_identity":{"original_task_id":"msg-test","conversation_id_cid":"123","session_id_sid":"original-sid","operation_id":"op-test","target_skill_name":"test-skill"},"turn_boundary":{"target_turn_record_count":4,"target_turn_line_range":"1-4"}}`), &m); err != nil {
		t.Fatal(err)
	}
	run := Run{Phases: map[string]agentReceipt{"generate": {TaskID: "msg-test", ConversationID: "123"}}}
	a := agentAdaptation{ExpectedSkillName: "test-skill"}
	files := map[string][]byte{
		"bindings/worker-job-msg-test.json": []byte(`{"job_id":"msg-test","operation_id":"op-test","conversation_id":"123","session_id":"original-sid","task_kind":"create"}`),
		"bindings/api-operation-test.json":  []byte(`{"id":"op-test","result":"{\"conversation_id\":\"123\",\"session_id\":\"original-sid\"}"}`),
		"trajectory/turn.jsonl": []byte(`{"role":"assistant","tool_calls":[{"id":"read","function":{"name":"Read","arguments":{"file_path":"/Users/test/DoubaoWork/skills/test-skill/SKILL.md"}}}]}
{"role":"tool","tool_call_id":"read","content":"name: test-skill"}
{"role":"assistant","tool_calls":[{"id":"exec","function":{"name":"Bash","arguments":{"command":"python3 /Users/test/DoubaoWork/skills/test-skill/scripts/multiagent_sync.py export --who solo"}}}]}
{"role":"tool","tool_call_id":"exec","content":"exited with code 0. stdout: {\"ok\": true}"}`),
	}
	if n, err := verifyForensic(files, m, run, a); err != nil || n != 2 {
		t.Fatalf("valid evidence: %d %v", n, err)
	}
	m.Target.SID = "later-sid"
	if _, err := verifyForensic(files, m, run, a); err == nil {
		t.Fatal("accepted later SID")
	}
	m.Target.SID = "original-sid"
	m.Boundary.Excluded = true
	if _, err := verifyForensic(files, m, run, a); err == nil {
		t.Fatal("accepted unrelated turn")
	}
	m.Boundary.Excluded = false
	delete(files, "bindings/api-operation-test.json")
	if _, err := verifyForensic(files, m, run, a); err == nil {
		t.Fatal("accepted missing operation binding")
	}
}

func TestTraceBindingAndSkillRead(t *testing.T) {
	m := traceManifest{Task: "msg-test", CID: "123", SID: "sid", Operation: "op"}
	m.Source.Records = 4
	run := Run{Phases: map[string]agentReceipt{"generate": {TaskID: "msg-test", ConversationID: "123"}}}
	a := agentAdaptation{ExpectedSkillName: "test-skill"}
	files := map[string][]byte{
		"binding_evidence.json": []byte(`{"task_id":"msg-test","conversation_id":"123","session_id":"sid","operation_id":"op","task_kind":"create","worker_record":{"job_id":"msg-test","operation_id":"op","conversation_id":"123","session_id":"sid"}}`),
		"trajectory_turn.jsonl": []byte(`{"role":"assistant","content":"先读 skill","tool_calls":[{"id":"read","function":{"name":"Read","arguments":{"file_path":"/Users/x/DoubaoWork/skills/test-skill/SKILL.md"}}}]}
{"role":"tool","tool_call_id":"read","content":"1\t---\n2\tname: test-skill"}
{"role":"assistant","content":null,"tool_calls":[{"id":"ls","function":{"name":"Bash","arguments":"{\"command\":\"ls /Users/x/DoubaoWork/skills/test-skill/\"}"}}]}
{"role":"tool","tool_call_id":"ls","content":[{"type":"text","text":"SKILL.md"}]}`),
	}
	if n, k, err := verifyTrace(files, m, run, a); err != nil || n != 2 || k != 2 {
		t.Fatalf("valid trace: %d %d %v", n, k, err)
	}
	m.SID = "other"
	if _, _, err := verifyTrace(files, m, run, a); err == nil {
		t.Fatal("accepted mismatched session")
	}
	m.SID = "sid"
	m.Source.Records = 5
	if _, _, err := verifyTrace(files, m, run, a); err == nil {
		t.Fatal("accepted wrong turn length")
	}
	m.Source.Records = 4
	a.ExpectedSkillName = "other-skill"
	if _, _, err := verifyTrace(files, m, run, a); err == nil {
		t.Fatal("accepted trace without target SKILL.md read")
	}
}
