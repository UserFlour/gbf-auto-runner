package tarou

import (
	"sort"
	"strings"
	"time"
)

// Treasure represents a single chest item inside a GBF battle result.
type Treasure struct {
	Box   string `json:"box"`
	Key   string `json:"key"`
	Count int    `json:"count"`
}

// DropRecord matches Tarou's DropInfo payload sent to POST /multiDrop.
type DropRecord struct {
	BattleID   string     `json:"battleId"`
	QuestID    string     `json:"questId,omitempty"`
	QuestName  string     `json:"questName,omitempty"`
	QuestImage string     `json:"questImage,omitempty"`
	Timestamp  int64      `json:"timestamp"`
	Reward     []Treasure `json:"reward"`
}

// QuestCatalogItem matches Tarou's GET /quest catalog entry.
type QuestCatalogItem struct {
	QuestID        string `json:"questId"`
	QuestName      string `json:"questName"`
	IsBlueBox      bool   `json:"isBlueBox"`
	IsBlueTreasure bool   `json:"isBlueTreasure"`
	TargetItemKey  string `json:"targetItemKey"`
}

// QuestStat matches Tarou's POST /stat response entry rendered by QuestCard.vue.
type QuestStat struct {
	QuestID         string `json:"questId"`
	QuestName       string `json:"questName"`
	IsBlueBox       bool   `json:"isBlueBox"`
	IsBlueTreasure  bool   `json:"isBlueTreasure"`
	TargetItemKey   string `json:"targetItemKey"`
	Total           int    `json:"total"`
	BlueChest       int    `json:"blueChest"`
	TargetItemCount int    `json:"targetItemCount"`
	LastDropTake    int    `json:"lastDropTake"`
	LastDropCount   int    `json:"lastDropCount"`
}

// HeatmapDay represents one day's raid count in RaidHeatmap.vue.
type HeatmapDay struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

// RaidHeatmap matches Tarou's GET /stat/heatmap response.
type RaidHeatmap struct {
	StartDate string       `json:"startDate"`
	EndDate   string       `json:"endDate"`
	Days      []HeatmapDay `json:"days"`
}

// StoredBuild persists a local battle build & action queue from POST /build/upsert.
type StoredBuild struct {
	Key        string         `json:"key"`
	PartyKey   string         `json:"partyKey"`
	UserName   string         `json:"userName"`
	QuestID    any            `json:"questId"`
	RaidID     any            `json:"raidId"`
	BossImage  string         `json:"bossImage"`
	Turn       int            `json:"turn"`
	CreateTime int64          `json:"createTime"`
	RealTime   any            `json:"realTime"`
	RealSpeed  any            `json:"realSpeed"`
	Point      any            `json:"point"`
	Damage     any            `json:"damage"`
	IsSolo     bool           `json:"isSolo"`
	NoReload   bool           `json:"noReload"`
	Deck       map[string]any `json:"deck"`
	Detail     map[string]any `json:"detail"`
}

var defaultQuestCatalog = []QuestCatalogItem{
	// 绯绯金 (17_20004) 副本
	{QuestID: "301061", QuestName: "大巴 (Proto Bahamut HL)", IsBlueBox: true, IsBlueTreasure: true, TargetItemKey: "17_20004"},
	{QuestID: "303181", QuestName: "阿卡夏 (Akasha HL)", IsBlueBox: true, IsBlueTreasure: true, TargetItemKey: "17_20004"},
	{QuestID: "305161", QuestName: "大公 (Grand Order HL)", IsBlueBox: true, IsBlueTreasure: true, TargetItemKey: "17_20004"},
	{QuestID: "303141", QuestName: "超巴 (Ultimate Bahamut HL)", IsBlueBox: false, IsBlueTreasure: false, TargetItemKey: "17_20004"},
	{QuestID: "300291", QuestName: "小巴 (Proto Bahamut)", IsBlueBox: false, IsBlueTreasure: false, TargetItemKey: "17_20004"},

	// 刻之流砂 / 沙漏 (10_215) 高难 & 复兴 & 禁祸 & 3.0 副本
	{QuestID: "305491", QuestName: "天元 (Hexachromatic Hierarch)", IsBlueBox: false, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305531", QuestName: "极法 (Dark Rapture Zero)", IsBlueBox: false, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305331", QuestName: "极巴 (Super Ultimate Bahamut)", IsBlueBox: false, IsBlueTreasure: false, TargetItemKey: "10_215"},

	// 复兴高难 六属 (Revans)
	{QuestID: "305381", QuestName: "无限 (Mugen HL)", IsBlueBox: true, IsBlueTreasure: true, TargetItemKey: "10_215"},
	{QuestID: "305391", QuestName: "迪亚斯波拉 (Diaspora HL)", IsBlueBox: true, IsBlueTreasure: true, TargetItemKey: "10_215"},
	{QuestID: "305401", QuestName: "齐格飞 (Siegfried HL)", IsBlueBox: true, IsBlueTreasure: true, TargetItemKey: "10_215"},
	{QuestID: "305411", QuestName: "希耶提 (Siete HL)", IsBlueBox: true, IsBlueTreasure: true, TargetItemKey: "10_215"},
	{QuestID: "305421", QuestName: "科斯莫斯 (Cosmos HL)", IsBlueBox: true, IsBlueTreasure: true, TargetItemKey: "10_215"},
	{QuestID: "305431", QuestName: "阿加斯蒂亚 (Agastia HL)", IsBlueBox: true, IsBlueTreasure: true, TargetItemKey: "10_215"},

	// 六龙 HL
	{QuestID: "305191", QuestName: "火龙 (Wilnas HL)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305201", QuestName: "水龙 (Wamdus HL)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305211", QuestName: "土龙 (Galleon HL)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305221", QuestName: "风龙 (Ewiyar HL)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305231", QuestName: "光龙 (Lu Woh HL)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305241", QuestName: "暗龙 (Fediel HL)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},

	// 玛格纳 3.0 六属
	{QuestID: "305611", QuestName: "火 3.0 (Colossus Ira)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305631", QuestName: "水 3.0 (Leviathan Mare)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305641", QuestName: "土 3.0 (Yggdrasil Arbos)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305601", QuestName: "风 3.0 (Tiamat Aura)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305591", QuestName: "光 3.0 (Luminiera Credo)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305621", QuestName: "暗 3.0 (Celeste Ater)", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},

	// 禁祸 六属
	{QuestID: "305711", QuestName: "火禁祸", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305721", QuestName: "水禁祸", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305731", QuestName: "土禁祸", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305741", QuestName: "风禁祸", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305751", QuestName: "光禁祸", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305761", QuestName: "暗禁祸", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},

	// 职武 / 法桑 / 巴布 / 贝利尔
	{QuestID: "305661", QuestName: "武极试炼", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305671", QuestName: "魔星试炼", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305681", QuestName: "神匠试炼", IsBlueBox: true, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "303281", QuestName: "法桑 HL (Lucilius HL)", IsBlueBox: false, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305171", QuestName: "巴布 (Beelzebub HL)", IsBlueBox: false, IsBlueTreasure: false, TargetItemKey: "10_215"},
	{QuestID: "305251", QuestName: "贝利尔 (Belial HL)", IsBlueBox: false, IsBlueTreasure: false, TargetItemKey: "10_215"},
}

func buildQuestCatalog(drops []DropRecord) []QuestCatalogItem {
	out := make([]QuestCatalogItem, 0, len(defaultQuestCatalog)+8)
	byID := make(map[string]int, len(defaultQuestCatalog)+8)
	for _, item := range defaultQuestCatalog {
		byID[item.QuestID] = len(out)
		out = append(out, item)
	}

	// Dynamically include any additional quest IDs seen in local drop records.
	for _, d := range drops {
		qid := strings.TrimSpace(d.QuestID)
		if qid == "" {
			continue
		}
		if _, exists := byID[qid]; exists {
			continue
		}
		hasBlue := false
		targetKey := "10_215"
		for _, r := range d.Reward {
			if r.Box == "11" {
				hasBlue = true
			}
			if r.Key == "17_20004" {
				targetKey = "17_20004"
			}
		}
		name := d.QuestName
		if name == "" {
			name = "副本 " + qid
		}
		byID[qid] = len(out)
		out = append(out, QuestCatalogItem{
			QuestID:        qid,
			QuestName:      name,
			IsBlueBox:      hasBlue,
			IsBlueTreasure: hasBlue && targetKey == "17_20004",
			TargetItemKey:  targetKey,
		})
	}
	return out
}

func computeQuestStats(drops []DropRecord, questIDs []string) []QuestStat {
	catalog := buildQuestCatalog(drops)
	catMap := make(map[string]QuestCatalogItem, len(catalog))
	nameToID := make(map[string]string, len(drops))
	for _, c := range catalog {
		catMap[c.QuestID] = c
	}
	for _, d := range drops {
		if d.QuestID != "" && d.QuestName != "" {
			nameToID[d.QuestName] = d.QuestID
		}
	}

	// Sort drops chronologically so lastDropTake and lastDropCount reflect exact pity counters.
	sorted := make([]DropRecord, len(drops))
	copy(sorted, drops)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Timestamp != sorted[j].Timestamp {
			return sorted[i].Timestamp < sorted[j].Timestamp
		}
		return sorted[i].BattleID < sorted[j].BattleID
	})

	results := make([]QuestStat, 0, len(questIDs))
	for _, qid := range questIDs {
		qid = strings.TrimSpace(qid)
		if qid == "" {
			continue
		}
		meta, ok := catMap[qid]
		if !ok {
			meta = QuestCatalogItem{
				QuestID:       qid,
				QuestName:     "副本 " + qid,
				IsBlueBox:     true,
				TargetItemKey: "10_215",
			}
		}

		st := QuestStat{
			QuestID:        meta.QuestID,
			QuestName:      meta.QuestName,
			IsBlueBox:      meta.IsBlueBox,
			IsBlueTreasure: meta.IsBlueTreasure,
			TargetItemKey:  meta.TargetItemKey,
		}

		sinceLastDrop := 0
		for _, d := range sorted {
			effID := d.QuestID
			if effID == "" && d.QuestName != "" {
				effID = nameToID[d.QuestName]
			}
			if effID != qid {
				continue
			}

			st.Total++
			hasBlue := false
			droppedTarget := 0
			for _, r := range d.Reward {
				if r.Box == "11" {
					hasBlue = true
				}
				if r.Key == meta.TargetItemKey {
					cnt := r.Count
					if cnt <= 0 {
						cnt = 1
					}
					droppedTarget += cnt
				}
			}
			if hasBlue {
				st.BlueChest++
			}

			step := 1
			if meta.IsBlueTreasure {
				if hasBlue {
					step = 1
				} else {
					step = 0
				}
			}
			sinceLastDrop += step

			if droppedTarget > 0 {
				st.TargetItemCount += droppedTarget
				st.LastDropTake = sinceLastDrop
				sinceLastDrop = 0
			}
		}
		st.LastDropCount = sinceLastDrop
		results = append(results, st)
	}
	return results
}

func computeRaidHeatmap(drops []DropRecord, now time.Time) RaidHeatmap {
	endUTC := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	startUTC := endUTC.AddDate(0, 0, -364)

	counts := make(map[string]int)
	for _, d := range drops {
		ts := d.Timestamp
		if ts <= 0 {
			continue
		}
		var t time.Time
		if ts > 1e11 {
			t = time.UnixMilli(ts).In(now.Location())
		} else {
			t = time.Unix(ts, 0).In(now.Location())
		}
		dayStr := t.Format("2006-01-02")
		counts[dayStr]++
	}

	days := make([]HeatmapDay, 0, len(counts))
	for dateStr, cnt := range counts {
		days = append(days, HeatmapDay{Date: dateStr, Count: cnt})
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })

	return RaidHeatmap{
		StartDate: startUTC.Format("2006-01-02"),
		EndDate:   endUTC.Format("2006-01-02"),
		Days:      days,
	}
}
