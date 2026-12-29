package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"image"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"fool_blog_go/internal/i18n"
	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
)

// clampPage 把页码限制在 [1, 最后一页]，超界时回到最后一页（total 为 0 时返回 1）
func clampPage(page int, total int64, pageSize int) int {
	if pageSize <= 0 {
		return 1
	}
	last := int((total + int64(pageSize) - 1) / int64(pageSize))
	if last < 1 {
		last = 1
	}
	if page > last {
		page = last
	}
	if page < 1 {
		page = 1
	}
	return page
}

// maxSearchLen 搜索词长度上限：LIKE '%关键词%' 本来就用不上索引，
// 再放任超长关键词只会让全表扫描更慢，这里截断到 50 个字符。
const maxSearchLen = 50

// trimSearchQuery 去掉首尾空白并截断过长的搜索词
func trimSearchQuery(q string) string {
	q = strings.TrimSpace(q)
	if r := []rune(q); len(r) > maxSearchLen {
		q = string(r[:maxSearchLen])
	}
	return q
}

// escapeLike 转义 LIKE 的通配符，避免用户输入的 % / _ 变成任意匹配
func escapeLike(s string) string {
	return strings.NewReplacer("%", `\%`, "_", `\_`).Replace(s)
}

// Index 首页：作者卡 + 订阅终端 + 精选七卡 + 状态条
func (h *Handler) Index() gin.HandlerFunc {
	return h.indexPage("home")
}

// visitorDelta 今日访客相对昨日的环比百分比。
// 取数口径与首页展示的 TodayVisitors 一致（visitor_stats 当日行），
// 昨日无记录时返回 has=false，模板不显示箭头。
func (h *Handler) visitorDelta(c *gin.Context) (int, bool) {
	// 缓存的是昨日访客数，今日数每次实时算，避免缓存把涨跌冻结一分钟
	var yesterday int64
	if v, ok := h.yVisitorCache.Get(); ok {
		yesterday = v.(int64)
	} else {
		yDate := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
		var stats model.VisitorStats
		if err := h.DB.Where("date = ?", yDate).First(&stats).Error; err == nil {
			yesterday = stats.TodayCount
		}
		h.yVisitorCache.Set(yesterday, 1*time.Minute)
	}
	if yesterday <= 0 {
		return 0, false
	}
	today := middleware.GetVisitorStats(c).TodayCount
	return int(float64(today-yesterday) / float64(yesterday) * 100), true
}

// indexPage 首页通用数据加载与渲染，tpl 指定模板名
func (h *Handler) indexPage(tpl string) gin.HandlerFunc {
	return func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 10

		// 首页的列表类数据（置顶/精选/AI/主列表/标签/公告/作者卡）与登录态无关，
		// 按页码缓存 30 秒。原来每次访问要跑 8~10 条 SQL，是全站最慢的页面。
		// 依赖实时状态的部分（订阅状态、访客环比）不进缓存，每次单独算。
		if cached, ok := h.indexCache.Get(); ok {
			if m, ok := cached.(map[int]gin.H); ok {
				if hit, ok := m[page]; ok {
					// 必须浅拷贝再写：缓存里存的是共享 map，
					// 两个请求同时命中时若直接往里写 CurrentUser，会互相覆盖 → 串号。
					data := make(gin.H, len(hit)+6)
					for k, v := range hit {
						data[k] = v
					}
					h.applyLiveIndexData(c, data)
					renderPage(c, tpl, http.StatusOK, data)
					return
				}
			}
		}

		var topArticles []model.Article
		qTop := h.DB.Preload("Author").Preload("Tags").
			Where("status = ? AND is_top = ? AND pin_hidden = ? AND (pin_expire_at IS NULL OR pin_expire_at > ?)",
				model.ArticleStatusPublished, model.ArticleTop, false, time.Now())
		service.ExcludeAI(qTop).Select(articleCardCols).
			Order("display_time DESC").Limit(5).Find(&topArticles)

		var articles []model.Article
		var total int64
		qCount := service.ExcludeAI(h.DB.Model(&model.Article{}).
			Where("status = ? AND is_top = ? AND pin_hidden = ?", model.ArticleStatusPublished, model.ArticleNotTop, false))
		qCount.Count(&total)
		// 「浏览全部 N 篇文章」要和 /posts 同口径：全部已发布、未隐藏，含置顶
		var allTotal int64
		qAll := service.ExcludeAI(h.DB.Model(&model.Article{}).
			Where("status = ? AND pin_hidden = ?", model.ArticleStatusPublished, false))
		qAll.Count(&allTotal)
		page = clampPage(page, total, pageSize)
		qList := service.ExcludeAI(h.DB.Preload("Author").Preload("Tags").
			Where("status = ? AND is_top = ? AND pin_hidden = ?", model.ArticleStatusPublished, model.ArticleNotTop, false))
		qList.Select(articleCardCols).Order("pin_bottom ASC, display_time DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)

		// 精选 7 张：置顶优先，不足则补最新
		const featLimit = 7
		featured := make([]model.Article, 0, featLimit)
		featured = append(featured, topArticles...)
		if len(featured) < featLimit {
			ids := make([]uint, 0, len(topArticles))
			for _, a := range topArticles {
				ids = append(ids, a.ID)
			}
			q := h.DB.Preload("Author").Preload("Tags").
				Where("status = ? AND pin_hidden = ?", model.ArticleStatusPublished, false)
			if len(ids) > 0 {
				q = q.Where("id NOT IN ?", ids)
			}
			var fill []model.Article
			service.ExcludeAI(q).Select(articleCardCols).
				Order("pin_bottom ASC, display_time DESC").Limit(featLimit - len(featured)).Find(&fill)
			featured = append(featured, fill...)
		}

		// AI 专区：只取 AI 作者的已发布文章，首页展示 5 篇（C1 布局：一大四小）。
		// 排序与主列表一致：置顶在前，其次按发布时间倒序。
		const aiZoneLimit = 5
		var aiArticles []model.Article
		// 置顶过期口径必须与主列表一致：不过滤的话，已过期的置顶会在 AI 专区
		// 继续排在最前面、模板照旧挂「置顶」徽标，而主列表已经不显示了。
		// 只对置顶项判过期，非置顶文章不受影响（pin_expire_at 可能留有余值）。
		qAI := service.OnlyAI(h.DB.Preload("Author").Preload("Tags").
			Where("status = ? AND pin_hidden = ?", model.ArticleStatusPublished, false))
		qAI = qAI.Where("(is_top = ? OR pin_expire_at IS NULL OR pin_expire_at > ?)",
			model.ArticleNotTop, time.Now())
		qAI.Select(articleCardCols).Order("is_top DESC, pin_bottom ASC, published_at DESC, created_at DESC").Limit(aiZoneLimit).Find(&aiArticles)

		var tags []model.Tag
		h.DB.Order("name").Find(&tags)

		site := h.loadSite()
		var announcementArticle *model.Article
		if site.AnnouncementArticleID != nil {
			h.DB.Where("id = ? AND status = ?", *site.AnnouncementArticleID, model.ArticleStatusPublished).First(&announcementArticle)
		}
		var aboutArticle *model.Article
		if site.AboutArticleID != nil {
			h.DB.Preload("Author").Preload("Tags").Where("id = ? AND status = ?", *site.AboutArticleID, model.ArticleStatusPublished).First(&aboutArticle)
		}
		var authorUser *model.User
		if site.AuthorID != nil {
			h.DB.Where("id = ?", *site.AuthorID).First(&authorUser)
		}

		data := h.viewData(c, gin.H{
			"Title":       "首页",
			"TopArticles": topArticles,
			"Featured5":   featured,
			"AIArticles":  aiArticles,
			"Articles":    articles,
			"Tags":        tags,
			"Page":        page,
			"PageSize":    pageSize,
			"Total":       total,
			"AllTotal":    allTotal,
			"HasNext":     int64(page*pageSize) < total,
			"HasPrev":     page > 1,
		})
		data["AnnouncementArticle"] = announcementArticle
		data["AboutArticle"] = aboutArticle
		data["AuthorUser"] = authorUser
		data["FavCounts"] = h.favoriteCounts(topArticles, articles)

		// 写缓存前必须清掉登录态字段：viewData 会塞进 CurrentUser / UnreadNotifications，
		// 直接缓存会把 A 用户的头像、昵称、未读数发给 B 用户（串号）。
		// 这里复制一份再剔除，原始 data 保留给本次渲染。
		cacheable := make(gin.H, len(data))
		for k, v := range data {
			switch k {
			case "CurrentUser", "UnreadNotifications", "Subscribed",
				"VisitorDelta", "VisitorDeltaAbs", "HasVisitorDelta",
				// 访客数与 nonce 都是每请求独立/实时的：
				// 缓存 VisitNonce 会让多个访客共用同一个一次性 nonce，
				// 第二个人的信标会被判重放而丢弃，访客统计直接失效。
				"VisitNonce", "TodayVisitors", "TotalVisitors", "SiteSeconds",
				// 语言必须按请求重新注入：T/TF 是绑定到具体语言的闭包，
				// 缓存会把第一个访客的语言固化 30 秒，导致别人切了语言也看不到变化。
				"Lang", "LangName", "Langs", "T", "TF",
				// 更新公告：后台刚发布时应立即生效，不能被首页缓存固化 30 秒
				"LatestRelease":
				continue
			}
			cacheable[k] = v
		}
		m := make(map[int]gin.H)
		if v, ok := h.indexCache.Get(); ok {
			if old, ok := v.(map[int]gin.H); ok {
				m = old
			}
		}
		if len(m) < 20 {
			m[page] = cacheable
		}
		h.indexCache.Set(m, 30*time.Second)

		h.applyLiveIndexData(c, data)
		renderPage(c, tpl, http.StatusOK, data)
	}
}

// applyLiveIndexData 补齐依赖登录态 / 实时状态的首页字段。
// 这些不能进缓存：订阅状态是每个用户不同的，访客环比每分钟在变。
func (h *Handler) applyLiveIndexData(c *gin.Context, data gin.H) {
	// 语言同理：缓存里剔除了 Lang/T/TF，命中缓存时必须按本次请求重新算，
	// 否则页面会一直沿用缓存建立时那个访客的语言。
	langCode := middleware.CurrentLang(c)
	tr := i18n.Translator(langCode)
	data["Lang"] = langCode
	data["LangName"] = i18n.DisplayName(langCode)
	data["T"] = tr
	data["TF"] = i18n.TranslatorF(tr)
	data["Langs"] = langOptions()
	// 更新公告：缓存命中时也要重新查，保证后台一发布就立刻弹窗
	var latestRelease model.ReleaseNote
	if err := h.DB.Order("created_at DESC, id DESC").First(&latestRelease).Error; err == nil {
		data["LatestRelease"] = &latestRelease
	} else {
		delete(data, "LatestRelease")
	}
	// 前端 JS 用的翻译表：只导出 js.* 前缀的词条。
	// 必须是 template.JS，否则 html/template 会把 JSON 当字符串加引号转义。
	data["I18NJS"] = template.JS(i18n.JSJSON(langCode))

	// CurrentUser 必须先补回来：缓存里刻意剔除了它（否则会串号），
	// 但模板要靠它渲染导航头像、登录按钮、评论框。漏了这行会导致
	// 「登录后刷新一下就变回未登录」——缓存命中时页面上没有用户信息。
	cu := middleware.CurrentUser(c)
	data["CurrentUser"] = cu
	if cu != nil {
		data["UnreadNotifications"] = service.CountUnread(h.DB, cu.ID)
	} else {
		delete(data, "UnreadNotifications")
	}

	var subscribed bool
	if cu != nil {
		var subCount int64
		h.DB.Model(&model.Subscription{}).Where("user_id = ?", cu.ID).Count(&subCount)
		subscribed = subCount > 0
	}
	data["Subscribed"] = subscribed
	vd, hasVD := h.visitorDelta(c)
	data["VisitorDelta"] = vd
	data["VisitorDeltaAbs"] = int(math.Abs(float64(vd)))
	data["HasVisitorDelta"] = hasVD

	// 缓存里剔除了这些实时字段，这里按本次请求重新补上。
	// VisitNonce 必须是本次请求专属的，复用会导致访客信标被判重放。
	vs := middleware.GetVisitorStats(c)
	data["TodayVisitors"] = vs.TodayCount
	data["TotalVisitors"] = vs.TotalCount
	data["VisitNonce"] = middleware.VisitNonce(c)
	// 建站秒数每请求都变，不能缓存
	if site, ok := data["Site"].(model.SiteSetting); ok && site.SiteCreatedAt != nil {
		sec := int(time.Since(*site.SiteCreatedAt).Seconds())
		if sec < 0 {
			sec = 0
		}
		data["SiteSeconds"] = sec
	} else {
		data["SiteSeconds"] = 0
	}
}

// favoriteCounts 聚合统计给定文章的收藏数（一次查询），返回 articleID -> 收藏数
func (h *Handler) favoriteCounts(lists ...[]model.Article) map[uint]int {
	counts := map[uint]int{}
	var ids []uint
	for _, list := range lists {
		for _, a := range list {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return counts
	}
	type favRow struct {
		ArticleID uint
		Cnt       int
	}
	var rows []favRow
	h.DB.Model(&model.Favorite{}).
		Select("article_id, COUNT(*) as cnt").
		Where("article_id IN ?", ids).
		Group("article_id").Scan(&rows)
	for _, r := range rows {
		counts[r.ArticleID] = r.Cnt
	}
	return counts
}

// shouldCountView 判断这次文章访问是否计入浏览量。
//
// 四个条件：
//  1. 爬虫/自动化 UA → 不计（Meta 索引/链接预览等会轮换 IP 刷量）
//  2. 已登录用户是作者本人或管理员 → 不计（自己看自己不算读者）
//  3. 访客标识：登录用户按 user:<ID>，未登录按 ip:<真实IP>
//  4. 5 分钟窗口内同一访客同一文章只计一次（见 view_limiter.go）
func (h *Handler) shouldCountView(c *gin.Context, article model.Article) bool {
	// 爬虫/自动化工具不计浏览量：Meta 索引、链接预览等会用大量轮换 IP
	// 反复抓取同一篇文章，靠 IP 限频拦不住。
	if middleware.IsBot(c.GetHeader("User-Agent")) {
		return false
	}
	visitor := ""
	if u := middleware.CurrentUser(c); u != nil {
		if u.ID == article.AuthorID || u.IsAdmin() {
			return false
		}
		visitor = "user:" + strconv.FormatUint(uint64(u.ID), 10)
	} else {
		// 不再直接读 CF-Connecting-IP：该头客户端可以伪造，nginx 也没有覆盖它。
		// c.ClientIP() 取自 nginx 按 realip 还原后传回的 X-Forwarded-For。
		ip := c.ClientIP()
		if ip == "" {
			return false
		}
		visitor = "ip:" + ip
	}
	return h.viewLimiter.Allow(article.ID, visitor)
}

// ArticleDetail 文章详情
func (h *Handler) ArticleDetail() gin.HandlerFunc {
	return func(c *gin.Context) {
		slug := c.Param("slug")
		var article model.Article
		// 按 slug 或 id 查找（单次查询）
		if err := h.DB.Preload("Author").Preload("Tags").
			Where("status = ? AND (slug = ? OR id = ?)", model.ArticleStatusPublished, slug, slug).
			First(&article).Error; err != nil {
			log.Printf("[ArticleDetail] %q not found: %v", slug, err)
			h.notFoundPage(c)
			return
		}
		// 重新渲染 contentHTML，注入代码语言标签。
		// 渲染结果只取决于正文源文本，按正文哈希缓存，正文一改就自动失效。
		if cached, ok := h.contentCache.Get(article.ID, article.ContentMD); ok {
			article.ContentHTML = cached
		} else if rendered, err := service.RenderMarkdown(article.ContentMD); err == nil {
			article.ContentHTML = service.FixImageURLs(rendered)
			h.contentCache.Set(article.ID, article.ContentMD, article.ContentHTML)
		}
		// 浏览量 +1：同一访客 5 分钟内对同一篇文章只计一次，
		// 避免刷新页面、来回切换重复计数。管理员和作者本人不计数。
		if h.shouldCountView(c, article) {
			h.DB.Model(&model.Article{}).Where("id = ?", article.ID).
				UpdateColumn("view_count", gorm.Expr("view_count + 1"))
			article.ViewCount++
		}

		toc := service.ExtractTOC(article.ContentHTML)

		sortOrder := c.DefaultQuery("sort", "new") // new 或 hot
		if sortOrder != "hot" {
			sortOrder = "new"
		}

		// 评论分页：按「根评论」分页，子回复随所在根评论一起加载。
		// 原来一次把整篇文章的评论连 User/Parent 预加载全查出来，评论多了文章页只会越来越慢。
		const commentPageSize = 20
		commentPage, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if commentPage < 1 {
			commentPage = 1
		}
		// 先轻量取一遍树结构（只有 id/parent_id/点赞数/时间），用来算根评论、分页和当前页的子树
		type commentNode struct {
			ID        uint
			ParentID  uint
			LikeCount int
			CreatedAt time.Time
		}
		var allNodes []commentNode
		h.DB.Model(&model.Comment{}).
			Select("id", "parent_id", "like_count", "created_at").
			Where("article_id = ? AND status = ?", article.ID, model.CommentStatusNormal).
			Order("created_at ASC, id ASC").
			Find(&allNodes)

		nodeExists := make(map[uint]bool, len(allNodes))
		for _, n := range allNodes {
			nodeExists[n.ID] = true
		}
		childrenIDs := make(map[uint][]uint)
		rootNodes := make([]commentNode, 0, len(allNodes))
		for _, n := range allNodes {
			if n.ParentID > 0 {
				// 兜底：父评论可能已被删除、被隐藏或未过审，不在结果集里。
				// 这种孤儿评论按根评论展示，否则它永远挂不上树（线上曾出现 #73）。
				if nodeExists[n.ParentID] {
					childrenIDs[n.ParentID] = append(childrenIDs[n.ParentID], n.ID)
					continue
				}
			}
			rootNodes = append(rootNodes, n)
		}
		if sortOrder == "hot" {
			sort.SliceStable(rootNodes, func(i, j int) bool {
				if rootNodes[i].LikeCount != rootNodes[j].LikeCount {
					return rootNodes[i].LikeCount > rootNodes[j].LikeCount
				}
				return rootNodes[i].CreatedAt.After(rootNodes[j].CreatedAt)
			})
		}
		rootTotal := int64(len(rootNodes))
		commentPage = clampPage(commentPage, rootTotal, commentPageSize)
		pageStart := (commentPage - 1) * commentPageSize
		pageEnd := pageStart + commentPageSize
		if pageStart > len(rootNodes) {
			pageStart = len(rootNodes)
		}
		if pageEnd > len(rootNodes) {
			pageEnd = len(rootNodes)
		}
		pageRoots := rootNodes[pageStart:pageEnd]

		// 楼层号偏移 = 当前页之前所有根评论及其回复的总数，
		// 楼层按展平后的顺序连续编号，不能直接用根评论下标（回复也会占楼层）
		floorOffset := 0
		stack := make([]uint, 0, pageStart)
		for _, r := range rootNodes[:pageStart] {
			stack = append(stack, r.ID)
		}
		for len(stack) > 0 {
			id := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			floorOffset++
			stack = append(stack, childrenIDs[id]...)
		}

		// 收集当前页根评论及其全部后代（更深的回复压平到第二层，但仍在同一棵子树里）
		pageIDs := make([]uint, 0, len(pageRoots))
		queue := make([]uint, 0, len(pageRoots))
		for _, r := range pageRoots {
			pageIDs = append(pageIDs, r.ID)
			queue = append(queue, r.ID)
		}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			for _, cid := range childrenIDs[id] {
				pageIDs = append(pageIDs, cid)
				queue = append(queue, cid)
			}
		}

		var comments []model.Comment
		if len(pageIDs) > 0 {
			h.DB.Preload("User").Preload("Parent.User").
				Where("id IN ?", pageIDs).
				Order("created_at ASC, id ASC").
				Find(&comments)
		}
		// 热门排序：和原来一样，根评论与子回复都按点赞数、时间排
		if sortOrder == "hot" {
			sort.SliceStable(comments, func(i, j int) bool {
				if comments[i].LikeCount != comments[j].LikeCount {
					return comments[i].LikeCount > comments[j].LikeCount
				}
				return comments[i].CreatedAt.After(comments[j].CreatedAt)
			})
		}
		// 加载当前用户对本页评论的点赞状态（只查当前页的 comment_id）
		commentLikedMap := make(map[uint]bool)
		if u := middleware.CurrentUser(c); u != nil && len(comments) > 0 {
			var commentIDs []uint
			for _, cm := range comments {
				commentIDs = append(commentIDs, cm.ID)
			}
			var likedIDs []uint
			h.DB.Model(&model.CommentLike{}).Where("user_id = ? AND comment_id IN ?", u.ID, commentIDs).Pluck("comment_id", &likedIDs)
			for _, id := range likedIDs {
				commentLikedMap[id] = true
			}
		}

		// 构建评论树，展平为带深度的列表
		type CommentItem struct {
			Comment model.Comment
			Depth   int
		}
		nodeMap := make(map[uint]*model.Comment, len(comments))
		for i := range comments {
			nodeMap[comments[i].ID] = &comments[i]
		}
		childrenMap := make(map[uint][]model.Comment)
		for _, cm := range comments {
			if cm.ParentID > 0 {
				if _, ok := nodeMap[cm.ParentID]; !ok {
					// 父评论不在当前页子树里（只有孤儿根评论会这样），它本身就在 pageRoots 里
					continue
				}
				childrenMap[cm.ParentID] = append(childrenMap[cm.ParentID], cm)
			}
		}
		rootComments := make([]model.Comment, 0, len(pageRoots))
		for _, r := range pageRoots {
			if cm, ok := nodeMap[r.ID]; ok {
				c := *cm
				// 孤儿根评论：父评论已不在正常评论里，清掉 ParentID，不显示「回复 @某某」
				if c.ParentID > 0 && !nodeExists[c.ParentID] {
					c.ParentID = 0
				}
				rootComments = append(rootComments, c)
			}
		}
		// 只展示两层：根评论 + 一层回复。
		// 更深的回复（回复了某条回复）压平到第二层，保留各自的 ParentID，
		// 这样「回复 @某某」仍然显示实际被回复的人。
		var flatList []CommentItem
		var flatten func(list []model.Comment, depth int)
		flatten = func(list []model.Comment, depth int) {
			for _, cm := range list {
				flatList = append(flatList, CommentItem{Comment: cm, Depth: depth})
				// depth>=1 时子回复不再增加缩进，按同层展开
				flatten(childrenMap[cm.ID], depth+1)
			}
		}
		flatten(rootComments, 0)
		for i := range flatList {
			if flatList[i].Depth > 1 {
				flatList[i].Depth = 1
			}
		}

		var liked bool
		var subscribed bool
		var favorited bool
		if u := middleware.CurrentUser(c); u != nil {
			var count int64
			h.DB.Model(&model.ArticleLike{}).Where("article_id = ? AND user_id = ?", article.ID, u.ID).Count(&count)
			liked = count > 0
			var subCount int64
			h.DB.Model(&model.Subscription{}).Where("user_id = ?", u.ID).Count(&subCount)
			subscribed = subCount > 0
			var favCount int64
			h.DB.Model(&model.Favorite{}).Where("article_id = ? AND user_id = ?", article.ID, u.ID).Count(&favCount)
			favorited = favCount > 0
		}

		var aiReviewHTML template.HTML
		if article.AIReview != "" {
			if rendered, err := service.RenderAIReview(article.AIReview); err == nil {
				aiReviewHTML = template.HTML(rendered)
			}
		}

		// 相关文章 / 上一篇下一篇只在同一内容池内推荐：
		// 读用户文章时不推 AI 文章，读 AI 文章时不推用户文章。
		samePool := func(q *gorm.DB) *gorm.DB {
			if article.IsAI {
				return service.OnlyAI(q)
			}
			return service.ExcludeAI(q)
		}

		var relatedArticles []model.Article
		if len(article.Tags) > 0 {
			// 相关文章按文章 ID 缓存 10 分钟：同一篇文章的推荐结果很少变，
			// 但每次访问都要跑 JOIN + DISTINCT + 排序，是全站最贵的查询之一。
			// 新文章发布后最多 10 分钟才可能出现在别人的相关推荐里，可接受。
			if v, ok := h.relatedCache.Get(); ok {
				if m, ok := v.(map[uint][]model.Article); ok {
					relatedArticles = m[article.ID]
				}
			}
			if relatedArticles == nil {
				var tagIDs []uint
				for _, t := range article.Tags {
					tagIDs = append(tagIDs, t.ID)
				}
				// 分两步查：先只取 ID，再按 ID 查详情。
				// 原来一条 SELECT DISTINCT articles.* + JOIN + ORDER BY：
				// DISTINCT 让 MySQL 建临时表再文件排序，压测时单条要 9~10 秒。
				var relatedIDs []uint
				samePool(h.DB.Model(&model.Article{}).
					Joins("JOIN article_tags at ON at.article_id = articles.id").
					Where("at.tag_id IN ? AND articles.id != ? AND articles.status = ?",
						tagIDs, article.ID, model.ArticleStatusPublished)).
					Group("articles.id").
					Order("MAX(articles.created_at) DESC").
					Limit(6).Pluck("articles.id", &relatedIDs)
				if len(relatedIDs) > 0 {
					h.DB.Preload("Tags").Where("id IN ?", relatedIDs).
						Order("created_at DESC").Find(&relatedArticles)
				}
				// 写回缓存
				m := make(map[uint][]model.Article)
				if v, ok := h.relatedCache.Get(); ok {
					if old, ok := v.(map[uint][]model.Article); ok {
						m = old
					}
				}
				m[article.ID] = relatedArticles
				h.relatedCache.Set(m, 10*time.Minute)
			}
		}

		// 上一篇/下一篇：与前台列表同口径（display_time 倒序），取相邻两篇
		prevArticle, nextArticle := h.loadNeighborArticles(&article)

		// AI 发布的文章要在正文里明确标注，读者需知道内容由 AI 生成
		isAIArticle := article.IsAI
		renderFront(c, "article", h.viewData(c, gin.H{
			"Title":        article.Title,
			"Article":      article,
			"IsAIArticle":  isAIArticle,
			"TOC":          toc,
			"CommentItems": flatList,
			"CommentCount": len(allNodes),
			"CommentLiked": commentLikedMap,
			"SortOrder":    sortOrder,
			// 评论分页（按根评论分页，CommentCount 仍是评论总数）
			"CommentPage":        commentPage,
			"CommentRootTotal":   rootTotal,
			"CommentPageSize":    commentPageSize,
			"CommentHasPrev":     commentPage > 1,
			"CommentHasNext":     int64(commentPage*commentPageSize) < rootTotal,
			"CommentFloorOffset": floorOffset,
			"Liked":              liked,
			"Favorited":          favorited,
			"Subscribed":         subscribed,
			"AIReviewHTML":       aiReviewHTML,
			"RelatedArticles":    relatedArticles,
			"PrevArticle":        prevArticle,
			"NextArticle":        nextArticle,
			// 详情页样式表要在 head 里引入，由 partials.html 判断这个标记
			"ArticleNewCSS": true,
		}))
	}
}

// loadNeighborArticles 一次查出当前文章的上一篇和下一篇。
// 比较绑定完整 DisplayTime，保留小数秒，避免同一秒内的文章被跳过。
// SQLite 不接受以括号开头的 (SELECT ...) UNION ALL (SELECT ...)，
// 所以两边都包成派生表；MySQL 同样支持这种写法。AI/非 AI 池子过滤仍然生效。
func (h *Handler) loadNeighborArticles(article *model.Article) (prevArticle, nextArticle *model.Article) {
	type pnRow struct {
		model.Article
		Dir int
	}
	var pnRows []pnRow
	poolCond := "is_ai = ?"
	isAI := 0
	if article.IsAI {
		isAI = 1
	}
	h.DB.Raw(`
		SELECT * FROM (
			SELECT articles.*, 0 AS dir FROM articles
			 WHERE status = ? AND `+poolCond+` AND (display_time, id) < (?, ?)
			 ORDER BY display_time DESC, id DESC LIMIT 1
		) AS prev_neighbor
		UNION ALL
		SELECT * FROM (
			SELECT articles.*, 1 AS dir FROM articles
			 WHERE status = ? AND `+poolCond+` AND (display_time, id) > (?, ?)
			 ORDER BY display_time ASC, id ASC LIMIT 1
		) AS next_neighbor`,
		model.ArticleStatusPublished, isAI, article.DisplayTime, article.ID,
		model.ArticleStatusPublished, isAI, article.DisplayTime, article.ID,
	).Scan(&pnRows)
	for i := range pnRows {
		if pnRows[i].Dir == 0 {
			prevArticle = &pnRows[i].Article
		} else {
			nextArticle = &pnRows[i].Article
		}
	}
	return prevArticle, nextArticle
}

// Search 文章搜索（标题/摘要/正文/标签）
func (h *Handler) Search() gin.HandlerFunc {
	return func(c *gin.Context) {
		q := trimSearchQuery(c.Query("q"))
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var articles []model.Article
		var total int64
		if q != "" {
			like := "%" + escapeLike(q) + "%"
			subTag := h.DB.Table("article_tags at").
				Select("at.article_id").
				Joins("JOIN tags t ON t.id = at.tag_id").
				Where("t.name LIKE ?", like)

			countQ := h.DB.Model(&model.Article{}).
				Where("status = ? AND pin_hidden = ?", model.ArticleStatusPublished, false).
				Where("title LIKE ? OR summary LIKE ? OR content_md LIKE ? OR id IN (?)",
					like, like, like, subTag)
			countQ.Count(&total)
			page = clampPage(page, total, pageSize)

			// 搜索结果要显示阅读时长（按正文字数算），所以这里保留 content_md；
			// content_html 用不到，不查。
			h.DB.Select(articleCardCols+", articles.content_md").
				Preload("Author").Preload("Tags").
				Where("status = ? AND pin_hidden = ?", model.ArticleStatusPublished, false).
				Where("title LIKE ? OR summary LIKE ? OR content_md LIKE ? OR id IN (?)",
					like, like, like, subTag).
				Order("published_at DESC, created_at DESC").
				Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)
		}
		renderFront(c, "search", h.viewData(c, gin.H{
			"Title":    "搜索: " + q,
			"Q":        q,
			"Articles": articles,
			"Page":     page,
			"PageSize": pageSize,
			"Total":    total,
			"HasNext":  int64(page*pageSize) < total,
			"HasPrev":  page > 1,
		}))
	}
}

// TagList 所有标签
func (h *Handler) TagList() gin.HandlerFunc {
	return func(c *gin.Context) {
		var tags []model.Tag
		h.DB.Order("name").Find(&tags)

		type _tagCount struct {
			TagID uint
			Count int64
		}
		var _tcList []_tagCount
		// 显式过滤软删除：这里用的是裸表名 + 字符串 JOIN，GORM 不会自动给
		// join 进来的 articles 表附加 deleted_at 条件，回收站里的文章会被算进计数，
		// 导致 /tags 的数字比 /tag/:id 页面多。
		h.DB.Table("article_tags").
			Select("tag_id, COUNT(*) AS count").
			Joins("JOIN articles ON articles.id = article_tags.article_id").
			Where("articles.status = ? AND articles.pin_hidden = ? AND articles.deleted_at IS NULL", model.ArticleStatusPublished, false).
			Group("tag_id").
			Find(&_tcList)
		tagCounts := make(map[uint]int64)
		for _, t := range _tcList {
			tagCounts[t.TagID] = t.Count
		}

		renderFront(c, "tags", h.viewData(c, gin.H{
			"Title":     "标签",
			"Tags":      tags,
			"TagCounts": tagCounts,
		}))
	}
}

// TagDetail 标签下的文章
func (h *Handler) TagDetail() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var tag model.Tag
		if err := h.DB.First(&tag, id).Error; err != nil {
			h.notFoundPage(c)
			return
		}

		var total int64
		h.DB.Model(&model.Article{}).
			Joins("JOIN article_tags at ON at.article_id = articles.id").
			Where("at.tag_id = ? AND articles.status = ? AND articles.pin_hidden = ?", tag.ID, model.ArticleStatusPublished, false).
			Count(&total)
		page = clampPage(page, total, pageSize)

		var articles []model.Article
		h.DB.Select(articleCardCols).Preload("Author").Preload("Tags").
			Joins("JOIN article_tags at ON at.article_id = articles.id").
			Where("at.tag_id = ? AND articles.status = ? AND articles.pin_hidden = ?", tag.ID, model.ArticleStatusPublished, false).
			Order("articles.published_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)

		renderFront(c, "tag", h.viewData(c, gin.H{
			"Title":    "标签: " + tag.Name,
			"Tag":      tag,
			"Articles": articles,
			"Page":     page,
			"PageSize": pageSize,
			"Total":    total,
			"HasNext":  int64(page*pageSize) < total,
			"HasPrev":  page > 1,
		}))
	}
}

// ArchiveArticles 归档页时间轴卡片分页接口：按发布时间倒序返回文章，
// 供前端滚动到底时懒加载，避免一次性把所有文章塞进归档页 HTML。
func (h *Handler) ArchiveArticles() gin.HandlerFunc {
	return func(c *gin.Context) {
		const pageSize = 8
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}

		query := h.DB.Model(&model.Article{}).Where("status = ? AND pin_hidden = ?", model.ArticleStatusPublished, false)
		if tagID := c.Query("tag"); tagID != "" {
			query = query.Joins("JOIN article_tags at ON at.article_id = articles.id").
				Where("at.tag_id = ?", tagID)
		}
		// 归档懒加载接口与归档页同口径，排除 AI 文章
		query = service.ExcludeAI(query)

		var total int64
		query.Count(&total)
		page = clampPage(page, total, pageSize)

		var articles []model.Article
		query.Select("id", "title", "slug", "summary", "cover", "cover_pos", "created_at", "published_at").
			Order("published_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)

		items := make([]gin.H, len(articles))
		defaultCover := h.loadSite().DefaultCover
		for i, a := range articles {
			t := a.CreatedAt
			if a.PublishedAt != nil {
				t = *a.PublishedAt
			}
			cover := a.Cover
			if cover == "" {
				cover = defaultCover
			}
			items[i] = gin.H{
				"id": a.ID, "slug": a.Slug, "title": a.Title, "summary": a.Summary,
				"cover": cover, "cover_pos": a.CoverPos,
				"year": t.Year(), "date": t.Format("2006-01-02"),
			}
		}

		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{
			"items": items, "page": page, "total": total,
			"has_next": int64(page*pageSize) < total,
		}})
	}
}

// Archive 归档
type archiveYear struct {
	Year          int
	Months        []archiveMonth
	TotalArticles int
}

type archiveMonth struct {
	Month    int
	Articles []model.Article
}

func (h *Handler) Archive() gin.HandlerFunc {
	return func(c *gin.Context) {
		tagID := c.Query("tag")
		var tagName string
		var filterTag bool

		var articles []model.Article
		query := h.DB.Select("id", "title", "slug", "summary", "cover", "created_at", "published_at").Where("status = ? AND pin_hidden = ?", model.ArticleStatusPublished, false)

		if tagID != "" {
			var tag model.Tag
			if err := h.DB.First(&tag, tagID).Error; err == nil {
				tagName = tag.Name
				filterTag = true
				query = query.Joins("JOIN article_tags at ON at.article_id = articles.id").
					Where("at.tag_id = ?", tagID)
			}
		}

		// 归档不展示 AI 作者的文章（需求 1）
		query = service.ExcludeAI(query)

		query.Order("published_at DESC").Find(&articles)

		groups := map[int]map[int][]model.Article{}
		for _, a := range articles {
			t := a.CreatedAt
			if a.PublishedAt != nil {
				t = *a.PublishedAt
			}
			y, m := t.Year(), int(t.Month())
			if _, ok := groups[y]; !ok {
				groups[y] = map[int][]model.Article{}
			}
			groups[y][m] = append(groups[y][m], a)
		}

		var years []archiveYear
		var ys []int
		for y := range groups {
			ys = append(ys, y)
		}
		sort.Sort(sort.Reverse(sort.IntSlice(ys)))
		for _, y := range ys {
			months := groups[y]
			var ms []int
			for m := range months {
				ms = append(ms, m)
			}
			sort.Sort(sort.Reverse(sort.IntSlice(ms)))
			var mList []archiveMonth
			for _, m := range ms {
				mList = append(mList, archiveMonth{Month: m, Articles: months[m]})
			}
			totalArticles := 0
			for _, m := range mList {
				totalArticles += len(m.Articles)
			}
			years = append(years, archiveYear{Year: y, Months: mList, TotalArticles: totalArticles})
		}

		var tags []model.Tag
		h.DB.Order("name").Find(&tags)

		type _tagCount struct {
			TagID uint
			Count int64
		}
		var _tcList []_tagCount
		// 裸表名 + 字符串 JOIN 时 GORM 不会给 articles 附加软删除条件，必须显式过滤
		qArcTag := service.ExcludeAI(h.DB.Table("article_tags").
			Select("tag_id, COUNT(*) AS count").
			Joins("JOIN articles ON articles.id = article_tags.article_id").
			Where("articles.status = ? AND articles.pin_hidden = ? AND articles.deleted_at IS NULL", model.ArticleStatusPublished, false))
		qArcTag.Group("tag_id").Find(&_tcList)
		tagCounts := make(map[uint]int64)
		for _, t := range _tcList {
			tagCounts[t.TagID] = t.Count
		}

		renderFront(c, "archive", h.viewData(c, gin.H{
			"Title":     "归档",
			"Years":     years,
			"Tags":      tags,
			"TagName":   tagName,
			"TagID":     tagID,
			"FilterTag": filterTag,
			"TagCounts": tagCounts,
		}))
	}
}

// Guestbook 留言板
func (h *Handler) Guestbook() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == "POST" {
			u := middleware.CurrentUser(c)
			if u == nil {
				c.Redirect(http.StatusFound, "/login")
				return
			}
			content := strings.TrimSpace(c.PostForm("content"))
			gbPath := "/guestbook"
			if isUINewRequest(c) { gbPath = "/guestbook_new" }
			if content == "" {
				c.Redirect(http.StatusFound, gbPath+"?error=1")
				return
			}
			// 敏感词快速过滤 + AI 语义审核
			if safe, reason := h.checkUserText(content, "留言"); !safe {
				c.Redirect(http.StatusFound, gbPath+"?error=2&reason="+url.QueryEscape(reason))
				return
			}
			msg := &model.Message{
				UserID:    u.ID,
				Nickname:  u.Nickname,
				Content:   content,
				IP:        c.ClientIP(),
				Status:    model.MessageStatusNormal,
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			}
			if err := h.DB.Create(msg).Error; err != nil {
				log.Printf("[Guestbook] 保存留言失败 user=%d: %v", u.ID, err)
				c.Redirect(http.StatusFound, gbPath+"?error=3")
				return
			}
			go service.GrantExp(h.DB, u.ID, service.ExpGuestbook, "guestbook")
			c.Redirect(http.StatusFound, gbPath+"?posted=1")
			return
		}

		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var total int64
		h.DB.Model(&model.Message{}).Where("status = ?", model.MessageStatusNormal).Count(&total)
		page = clampPage(page, total, pageSize)

		var messages []model.Message
		h.DB.Preload("User").
			Where("status = ?", model.MessageStatusNormal).
			Order("created_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&messages)

		renderFront(c, "guestbook", h.viewData(c, gin.H{
			"Title":    "留言板",
			"Messages": messages,
			"Page":     page,
			"PageSize": pageSize,
			"Total":    total,
			"HasNext":  int64(page*pageSize) < total,
			"HasPrev":  page > 1,
		}))
	}
}

// About 关于页面
func (h *Handler) About() gin.HandlerFunc {
	return func(c *gin.Context) {
		site := h.loadSite()
		var aboutArticle *model.Article
		if site.AboutArticleID != nil {
			h.DB.Preload("Author").Preload("Tags").Where("id = ? AND status = ?", *site.AboutArticleID, model.ArticleStatusPublished).First(&aboutArticle)
		}
		var authorUser *model.User
		if site.AuthorID != nil {
			h.DB.Where("id = ?", *site.AuthorID).First(&authorUser)
		}
		var favorited bool
		if u := middleware.CurrentUser(c); u != nil && aboutArticle != nil && aboutArticle.ID > 0 {
			var favCount int64
			h.DB.Model(&model.Favorite{}).Where("article_id = ? AND user_id = ?", aboutArticle.ID, u.ID).Count(&favCount)
			favorited = favCount > 0
		}
		renderFront(c, "about", h.viewData(c, gin.H{
			"Title":        "关于",
			"AboutArticle": aboutArticle,
			"AuthorUser":   authorUser,
			"Favorited":    favorited,
			// 关于页正文复用文章详情的正文样式（.art-body），
			// 否则会落到 app.css 里那套橙色的 .markdown-body 规则
			"ArticleNewCSS": true,
		}))
	}
}

// LikeArticle 点赞文章（每用户一次）
func (h *Handler) LikeArticle() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "请先登录"})
			return
		}
		id := c.Param("id")
		var a model.Article
		if err := h.DB.Where("id = ? AND status = ?", id, model.ArticleStatusPublished).First(&a).Error; err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "文章不存在"})
			return
		}
		var count int64
		h.DB.Model(&model.ArticleLike{}).Where("article_id = ? AND user_id = ?", a.ID, u.ID).Count(&count)
		if count > 0 {
			var realCount int64
			h.DB.Model(&model.ArticleLike{}).Where("article_id = ?", a.ID).Count(&realCount)
			c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "你已经点过赞了", "data": gin.H{"like_count": int(realCount), "liked": true}})
			return
		}
		// OnConflict DoNothing：并发点赞时唯一索引会拦住重复插入，
		// 用 RowsAffected 判断是否真的新增了一条，没新增就不发经验。
		// 点赞记录与计数放在同一事务里，避免出现「点了赞但计数没加」。
		var created bool
		err := h.DB.Transaction(func(tx *gorm.DB) error {
			createRes := tx.Clauses(clause.OnConflict{DoNothing: true}).
				Create(&model.ArticleLike{ArticleID: a.ID, UserID: u.ID})
			if createRes.Error != nil {
				return createRes.Error
			}
			if createRes.RowsAffected == 0 {
				return nil
			}
			created = true
			// 计数用原子 +1，不再「数一遍再写回去」：并发点赞时后者会互相覆盖。
			return tx.Model(&model.Article{}).Where("id = ?", a.ID).
				UpdateColumn("like_count", gorm.Expr("like_count + 1")).Error
		})
		if err != nil {
			log.Printf("[LikeArticle] 点赞失败 article=%d user=%d: %v", a.ID, u.ID, err)
			c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "点赞失败，请稍后重试"})
			return
		}
		var realCount int64
		h.DB.Model(&model.Article{}).Where("id = ?", a.ID).Pluck("like_count", &realCount)
		if created && a.AuthorID > 0 && a.AuthorID != u.ID {
			// 每日前 N 次点赞才给作者经验，防止连点刷经验。
			// 计数直接数「今天发出去的 article_liked 经验」，不另外插占位日志——
			// 经验日志列表会展示每条记录，伪造 Amount=0 的行会让用户看到「+0 EXP」。
			dayStart, dayEnd := todayRange()
			var todayLikes int64
			h.DB.Model(&model.ExpLog{}).
				Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?", a.AuthorID, "article_liked", dayStart, dayEnd).
				Count(&todayLikes)
			if todayLikes < service.DailyLikeGivenLimit {
				go service.GrantExp(h.DB, a.AuthorID, service.ExpLikeGiven, "article_liked", a.ID)
			}
			go service.Notify(h.DB, a.AuthorID, u.ID, model.NotifyArticleLiked, a.ID, 0)
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"like_count": int(realCount), "liked": true}})
	}
}

// PostComment 发表评论（要求登录）
func (h *Handler) PostComment() gin.HandlerFunc {
	return func(c *gin.Context) {
		isAJAX := strings.Contains(c.GetHeader("Accept"), "application/json") || c.GetHeader("X-Requested-With") == "XMLHttpRequest"
		cmtBase := "/article/"
		if isUINewRequest(c) {
			cmtBase = "/article_new/"
		}
		respond := func(code int, data gin.H) {
			if isAJAX {
				c.JSON(code, data)
			} else {
				c.Redirect(http.StatusFound, cmtBase+c.Param("id"))
			}
		}
		u := middleware.CurrentUser(c)
		if u == nil {
			if isAJAX {
				c.JSON(401, gin.H{"error": "请先登录"})
			} else {
				c.Redirect(http.StatusFound, "/login")
			}
			return
		}
		id := c.Param("id")
		var a model.Article
		if err := h.DB.Where("id = ? AND status = ?", id, model.ArticleStatusPublished).First(&a).Error; err != nil {
			respond(http.StatusNotFound, gin.H{"error": "文章不存在"})
			return
		}
		if a.PinLocked {
			respond(403, gin.H{"error": "此文章已锁定，暂不支持评论"})
			return
		}
		content := strings.TrimSpace(c.PostForm("content"))
		if content == "" {
			respond(400, gin.H{"error": "评论内容不能为空"})
			return
		}
		// 敏感词快速过滤 + AI 语义审核
		if safe, reason := h.checkUserText(content, "评论"); !safe {
			respond(400, gin.H{"error": reason})
			return
		}
		// parent_id 存「实际被回复的那条评论」，这样「回复 @某某」能显示对人。
		// 层级（最多两层）在渲染时压平，不在落库时改写。
		var parentID uint
		if pid := c.PostForm("parent_id"); pid != "" {
			if id, err := strconv.Atoi(pid); err == nil && id > 0 {
				var p model.Comment
				if err := h.DB.Select("id", "article_id", "status").First(&p, id).Error; err == nil &&
					p.ArticleID == a.ID && p.Status == model.CommentStatusNormal {
					parentID = p.ID
				}
			}
		}
		cm := &model.Comment{
			ArticleID: a.ID,
			UserID:    u.ID,
			ParentID:  parentID,
			Content:   content,
			IP:        c.ClientIP(),
			Status:    model.CommentStatusNormal,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		if err := h.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(cm).Error; err != nil {
				return err
			}
			return tx.Model(&model.Article{}).Where("id = ?", a.ID).
				UpdateColumn("comment_count", gorm.Expr("comment_count + 1")).Error
		}); err != nil {
			log.Printf("[PostComment] 保存评论失败 article=%d user=%d: %v", a.ID, u.ID, err)
			respond(http.StatusInternalServerError, gin.H{"error": "评论发表失败，请稍后重试"})
			return
		}
		// 每日评论经验上限：原来无限制，可以刷「发表→删除→再发」循环刷经验
		dayStart, dayEnd := todayRange()
		var todayComment int64
		h.DB.Model(&model.ExpLog{}).
			Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?", u.ID, "comment", dayStart, dayEnd).
			Count(&todayComment)
		if todayComment < service.DailyCommentLimit {
			go service.GrantExp(h.DB, u.ID, service.ExpComment, "comment")
		}
		if a.AuthorID > 0 && a.AuthorID != u.ID {
			go service.GrantExp(h.DB, a.AuthorID, service.ExpCommentGot, "comment_received")
		}
		// 作者回复评论：+3，每日上限 5 条。目的是鼓励作者回评、带动评论区氛围。
		if parentID > 0 && a.AuthorID == u.ID {
			var todayReply int64
			h.DB.Model(&model.ExpLog{}).
				Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?", u.ID, "author_reply", dayStart, dayEnd).
				Count(&todayReply)
			if todayReply < service.DailyAuthorReplyLimit {
				go service.GrantExp(h.DB, u.ID, service.ExpAuthorReply, "author_reply", a.ID)
			}
		}
		if parentID > 0 {
			var parent model.Comment
			if err := h.DB.First(&parent, parentID).Error; err == nil {
				go service.Notify(h.DB, parent.UserID, u.ID, model.NotifyCommentReply, a.ID, cm.ID)
			}
		} else {
			go service.Notify(h.DB, a.AuthorID, u.ID, model.NotifyCommentReceived, a.ID, cm.ID)
		}
		// 回传真实 ID 和最终 parent_id：前端据此渲染新评论行，
		// 保证「刚发的回复能立刻再被回复」且层级与服务端一致。
		respond(200, gin.H{
			"ok":        true,
			"msg":       "评论发表成功",
			"id":        cm.ID,
			"parent_id": cm.ParentID,
		})
	}
}

// LikeComment 评论点赞（每用户一次）
func (h *Handler) LikeComment() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "请先登录"})
			return
		}
		commentID := c.Param("comment_id")
		var cm model.Comment
		if err := h.DB.First(&cm, commentID).Error; err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "评论不存在"})
			return
		}
		if cm.Status != model.CommentStatusNormal {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "评论不存在"})
			return
		}
		var articleCount int64
		if err := h.DB.Model(&model.Article{}).
			Where("id = ? AND status = ?", cm.ArticleID, model.ArticleStatusPublished).
			Count(&articleCount).Error; err != nil || articleCount == 0 {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "文章不存在"})
			return
		}
		var count int64
		h.DB.Model(&model.CommentLike{}).Where("comment_id = ? AND user_id = ?", commentID, u.ID).Count(&count)
		if count > 0 {
			delRes := h.DB.Where("comment_id = ? AND user_id = ?", commentID, u.ID).Delete(&model.CommentLike{})
			if delRes.Error == nil && delRes.RowsAffected > 0 {
				if err := h.DB.Model(&model.Comment{}).Where("id = ?", cm.ID).
					UpdateColumn("like_count", gorm.Expr("CASE WHEN like_count > 0 THEN like_count - 1 ELSE 0 END")).Error; err != nil {
					log.Printf("[LikeComment] 更新点赞数失败 comment=%d: %v", cm.ID, err)
				}
			}
			var realCount int64
			h.DB.Model(&model.Comment{}).Where("id = ?", cm.ID).Pluck("like_count", &realCount)
			c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"like_count": int(realCount), "liked": false}})
			return
		}
		// OnConflict 防并发重复；只有真新增才算经验
		clRes := h.DB.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&model.CommentLike{CommentID: cm.ID, UserID: u.ID})
		if clRes.Error == nil && clRes.RowsAffected > 0 {
			if err := h.DB.Model(&model.Comment{}).Where("id = ?", cm.ID).
				UpdateColumn("like_count", gorm.Expr("like_count + 1")).Error; err != nil {
				log.Printf("[LikeComment] 更新点赞数失败 comment=%d: %v", cm.ID, err)
			}
		}
		var realCount int64
		h.DB.Model(&model.Comment{}).Where("id = ?", cm.ID).Pluck("like_count", &realCount)
		if clRes.Error == nil && clRes.RowsAffected > 0 && cm.UserID != u.ID {
			// 评论被点赞：+3，每日上限 5 次
			dayStart, dayEnd := todayRange()
			var todayLiked int64
			h.DB.Model(&model.ExpLog{}).
				Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?", cm.UserID, "comment_liked", dayStart, dayEnd).
				Count(&todayLiked)
			if todayLiked < service.DailyCommentLikedLimit {
				go service.GrantExp(h.DB, cm.UserID, service.ExpCommentLiked, "comment_liked", cm.ArticleID)
			}
			go service.Notify(h.DB, cm.UserID, u.ID, model.NotifyCommentLiked, cm.ArticleID, cm.ID)
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"like_count": int(realCount), "liked": true}})
	}
}

// ReportComment 举报评论
func (h *Handler) ReportComment() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "请先登录"})
			return
		}
		commentID := c.Param("comment_id")
		var cm model.Comment
		if err := h.DB.First(&cm, commentID).Error; err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "评论不存在"})
			return
		}
		if cm.Status != model.CommentStatusNormal {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "评论不存在"})
			return
		}
		var articleCount int64
		if err := h.DB.Model(&model.Article{}).
			Where("id = ? AND status = ?", cm.ArticleID, model.ArticleStatusPublished).
			Count(&articleCount).Error; err != nil || articleCount == 0 {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "文章不存在"})
			return
		}
		reason := strings.TrimSpace(c.PostForm("reason"))
		if reason == "" {
			c.JSON(http.StatusOK, gin.H{"code": 400, "msg": "请填写举报理由"})
			return
		}
		var existingReport model.CommentReport
		err := h.DB.Where("comment_id = ? AND user_id = ? AND status = ?", commentID, u.ID, 0).First(&existingReport).Error
		if err == nil {
			c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "你已经举报过了"})
			return
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "提交举报失败，请稍后重试"})
			return
		}
		report := &model.CommentReport{
			CommentID: cm.ID,
			UserID:    u.ID,
			Reason:    reason,
			Status:    0,
		}
		if err := h.DB.Create(report).Error; err != nil {
			log.Printf("[ReportComment] 保存举报失败 comment=%d user=%d: %v", cm.ID, u.ID, err)
			c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "提交举报失败，请稍后重试"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "已提交举报"})
	}
}

// viewData 注入公共模板上下文（站点配置、当前用户、壁纸 URL 等）
// langOpt 是语言切换器下拉里的一项。必须用具名类型：模板通过 .Code/.Name
// 取字段，匿名 struct 在跨调用赋值时类型不一致会导致取值为空。
type langOpt struct {
	Code string
	Name string
}

func langOptions() []langOpt {
	opts := make([]langOpt, 0, len(i18n.Supported()))
	for _, code := range i18n.Supported() {
		opts = append(opts, langOpt{Code: code, Name: i18n.DisplayName(code)})
	}
	return opts
}

func (h *Handler) viewData(c *gin.Context, data gin.H) gin.H {
	site := h.loadSite()
	if data == nil {
		data = gin.H{}
	}
	data["Site"] = site
	data["GitHubEnabled"] = strings.TrimSpace(h.Cfg.GitHub.ClientID) != "" && strings.TrimSpace(h.Cfg.GitHub.ClientSecret) != ""
	data["RequestURI"] = c.Request.RequestURI
	data["SiteHost"] = h.siteHost()
	// 语言：模板里用 {{ .T "nav.home" }} 取文案，带参数用 {{ .TF "pg.n_of" .Page }}
	langCode := middleware.CurrentLang(c)
	tr := i18n.Translator(langCode)
	data["Lang"] = langCode
	data["LangName"] = i18n.DisplayName(langCode)
	// 切换器下拉选项：用各语言自己的名字，任何界面语言下都认得出来
	data["Langs"] = langOptions()
	data["T"] = tr
	data["TF"] = i18n.TranslatorF(tr)
	// 前端 JS 文案表：必须是 template.JS，否则 html/template 会把 JSON
	// 当成普通字符串加引号转义，前端拿到的是字符串而非对象。
	data["I18NJS"] = template.JS(i18n.JSJSON(langCode))
	cu := middleware.CurrentUser(c)
	data["CurrentUser"] = cu
	if cu != nil {
		data["UnreadNotifications"] = service.CountUnread(h.DB, cu.ID)
	}
	data["Wallpaper"] = h.resolveWallpaper(site)
	// 壁纸源的子分类列表，供导航弹层渲染「uapis 具体类型」
	data["WallpaperCategories"] = uapisCategories
	// 热门文章 ID 集合，模板里用 {{ if $.HotIDs .ID }} 判断是否挂热门徽标
	data["HotIDs"] = h.hotArticleIDs()
	// 最新一条更新公告：前台弹窗用（前端按 localStorage 记录已看过的 ID，不重复弹）
	var latestRelease model.ReleaseNote
	if err := h.DB.Order("created_at DESC, id DESC").First(&latestRelease).Error; err == nil {
		data["LatestRelease"] = &latestRelease
	}
	// 隐私政策和用户协议文章 slug
	if site.PrivacyArticleID != nil {
		var article model.Article
		if err := h.DB.Select("slug", "id").First(&article, *site.PrivacyArticleID).Error; err == nil {
			if article.Slug != "" {
				data["PrivacyArticleSlug"] = article.Slug
			} else {
				data["PrivacyArticleSlug"] = strconv.Itoa(int(article.ID))
			}
		}
	}
	if site.TermsArticleID != nil {
		var article model.Article
		if err := h.DB.Select("slug", "id").First(&article, *site.TermsArticleID).Error; err == nil {
			if article.Slug != "" {
				data["TermsArticleSlug"] = article.Slug
			} else {
				data["TermsArticleSlug"] = strconv.Itoa(int(article.ID))
			}
		}
	}
	// 建站运行秒数：当前时间 - 建站时间
	if site.SiteCreatedAt != nil {
		sec := int(time.Since(*site.SiteCreatedAt).Seconds())
		if sec < 0 {
			sec = 0
		}
		data["SiteSeconds"] = sec
	} else {
		data["SiteSeconds"] = 0
	}
	vs := middleware.GetVisitorStats(c)
	data["TodayVisitors"] = vs.TodayCount
	data["TotalVisitors"] = vs.TotalCount
	// 页面级一次性 nonce：前端信标带回来用，防止直接 POST 刷访客数
	data["VisitNonce"] = middleware.VisitNonce(c)
	// 文章总浏览数（缓存 1 分钟）
	var totalArticleViews int64
	if v, ok := h.viewsCache.Get(); ok {
		totalArticleViews = v.(int64)
	} else {
		h.DB.Model(&model.Article{}).Select("COALESCE(SUM(view_count), 0)").Scan(&totalArticleViews)
		h.viewsCache.Set(totalArticleViews, 1*time.Minute)
	}
	data["TotalArticleViews"] = totalArticleViews
	return data
}

// notFoundPage 资源不存在时渲染 404 页面
func (h *Handler) notFoundPage(c *gin.Context) {
	// 顺带推荐几篇最近的文章：404 页面只给「返回首页」时用户基本直接离开，
	// 给点可点的内容能把一部分流量留在站内。
	// Select 里必须带 published_at —— 排序和模板日期都要用它。
	q := h.DB.Select("id, title, slug, summary, published_at, created_at").
		Where("status = ?", model.ArticleStatusPublished).
		Order("published_at DESC").
		Limit(4)
	var recommendations []model.Article
	service.ExcludeAI(q).Find(&recommendations)

	c.HTML(http.StatusNotFound, "404", h.viewData(c, gin.H{
		"Title":           "页面不存在",
		"Recommendations": recommendations,
	}))
}

// NotFound 自定义 404 页面
func (h *Handler) NotFound() gin.HandlerFunc {
	return func(c *gin.Context) {
		h.notFoundPage(c)
	}
}

// FavoriteArticle 收藏/取消收藏文章
func (h *Handler) FavoriteArticle() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "请先登录"})
			return
		}
		id := c.Param("id")
		var a model.Article
		if err := h.DB.Where("id = ? AND status = ?", id, model.ArticleStatusPublished).First(&a).Error; err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "文章不存在"})
			return
		}
		var count int64
		h.DB.Model(&model.Favorite{}).Where("article_id = ? AND user_id = ?", a.ID, u.ID).Count(&count)
		if count > 0 {
			// 已收藏→取消
			if err := h.DB.Where("article_id = ? AND user_id = ?", a.ID, u.ID).Delete(&model.Favorite{}).Error; err != nil {
				c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "取消收藏失败"})
				return
			}
			c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "已取消收藏", "data": gin.H{"favorited": false}})
			return
		}
		// 收藏：OnConflict 防并发重复插入；只有真的新增才算数
		createRes := h.DB.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&model.Favorite{ArticleID: a.ID, UserID: u.ID})
		if createRes.Error != nil {
			c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "收藏失败，请稍后重试"})
			return
		}
		if createRes.Error == nil && createRes.RowsAffected > 0 {
			// 收藏者 EXP（每日上限 3 次）
			dayStart, dayEnd := todayRange()
			var daily int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?",
				u.ID, "favorite_article", dayStart, dayEnd).Count(&daily)
			if daily < service.DailyFavoriteLimit {
				service.GrantExp(h.DB, u.ID, service.ExpFavorited, "favorite_article", a.ID)
			}
			// 作者 EXP：被收藏 +8，每日最多计 3 次，且同一用户对同一文章只算一次。
			// 「取消再收藏」不能重复领，靠 ExpLog 里「收藏者+文章」去重。
			if a.AuthorID > 0 && a.AuthorID != u.ID {
				authorDaily := h.countExpLogSince(a.AuthorID, "favorite_author", dayStart)
				alreadyCredited := h.hasExpLogSince("favorite_author", a.ID, time.Now().AddDate(0, 0, -365))
				if authorDaily < service.DailyFavoriteReceivedLimit && !alreadyCredited {
					service.GrantExp(h.DB, a.AuthorID, service.ExpFavoriteReceived, "favorite_author", a.ID)
				}
			}
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "收藏成功 +2 EXP", "data": gin.H{"favorited": true}})
	}
}

// UserProfile 用户个人主页
func (h *Handler) UserProfile() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var user model.User
		if err := h.DB.First(&user, id).Error; err != nil {
			h.notFoundPage(c)
			return
		}
		tab := c.DefaultQuery("tab", "favorites")
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var articles []model.Article
		var total int64

		switch tab {
		case "favorites":
			// 用户收藏的文章（只显示已发布）
			h.DB.Model(&model.Article{}).
				Joins("JOIN favorites ON favorites.article_id = articles.id").
				Where("favorites.user_id = ? AND articles.status = ? AND articles.pin_hidden = ?", user.ID, model.ArticleStatusPublished, false).
				Count(&total)
			page = clampPage(page, total, pageSize)

			h.DB.Preload("Tags").
				Select(articleCardCols).
				Joins("JOIN favorites ON favorites.article_id = articles.id").
				Where("favorites.user_id = ? AND articles.status = ? AND articles.pin_hidden = ?", user.ID, model.ArticleStatusPublished, false).
				Order("favorites.created_at DESC").
				Offset((page - 1) * pageSize).Limit(pageSize).
				Find(&articles)

		case "comments":
			h.DB.Model(&model.Comment{}).
				Joins("JOIN articles ON articles.id = comments.article_id").
				Where("comments.user_id = ? AND comments.status = ? AND articles.status = ? AND articles.pin_hidden = ? AND articles.deleted_at IS NULL",
					user.ID, model.CommentStatusNormal, model.ArticleStatusPublished, false).
				Count(&total)
			page = clampPage(page, total, pageSize)

			// 查文章标题
			type commentWithTitle struct {
				model.Comment
				ArticleTitle string `json:"article_title"`
			}
			var cwtList []commentWithTitle
			h.DB.Table("comments").
				Select("comments.*, articles.title AS article_title").
				Joins("JOIN articles ON articles.id = comments.article_id").
				Where("comments.user_id = ? AND comments.status = ? AND articles.status = ? AND articles.pin_hidden = ? AND articles.deleted_at IS NULL",
					user.ID, model.CommentStatusNormal, model.ArticleStatusPublished, false).
				Order("comments.created_at DESC").
				Offset((page - 1) * pageSize).Limit(pageSize).Find(&cwtList)

			levelTitle := service.GetLevelTitle(h.DB, user.Level)
			renderFront(c, "user_profile", h.viewData(c, gin.H{
				"Title":       user.Nickname + " 的个人主页",
				"ProfileUser": &user,
				"LevelTitle":  levelTitle,
				"Tab":         tab,
				"Comments":    cwtList,
				"Page":        page,
				"PageSize":    pageSize,
				"Total":       total,
				"HasNext":     int64(page*pageSize) < total,
				"HasPrev":     page > 1,
			}))
			return

		case "articles":
			// 仅管理员可查看发布的文章
			if !user.IsAdmin() {
				h.notFoundPage(c)
				return
			}
			h.DB.Model(&model.Article{}).
				Where("author_id = ? AND status = ? AND pin_hidden = ?", user.ID, model.ArticleStatusPublished, false).
				Count(&total)
			page = clampPage(page, total, pageSize)

			h.DB.Model(&model.Article{}).Select(articleCardCols).Preload("Tags").
				Where("author_id = ? AND status = ? AND pin_hidden = ?", user.ID, model.ArticleStatusPublished, false).
				Order("published_at DESC, created_at DESC").
				Offset((page - 1) * pageSize).Limit(pageSize).
				Find(&articles)
		}

		levelTitle := service.GetLevelTitle(h.DB, user.Level)
		renderFront(c, "user_profile", h.viewData(c, gin.H{
			"Title":       user.Nickname + " 的个人主页",
			"ProfileUser": &user,
			"LevelTitle":  levelTitle,
			"Tab":         tab,
			"Articles":    articles,
			"Page":        page,
			"PageSize":    pageSize,
			"Total":       total,
			"HasNext":     int64(page*pageSize) < total,
			"HasPrev":     page > 1,
		}))
	}
}

// NotificationsPage 当前用户的站内通知列表，打开即标记全部已读
func (h *Handler) NotificationsPage() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.Redirect(http.StatusFound, "/login")
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var total int64
		h.DB.Model(&model.Notification{}).Where("user_id = ?", u.ID).Count(&total)
		page = clampPage(page, total, pageSize)

		type notifyView struct {
			model.Notification
			ActorNickname string `json:"actor_nickname"`
			ActorAvatar   string `json:"actor_avatar"`
			ArticleTitle  string `json:"article_title"`
			ArticleSlug   string `json:"article_slug"`
		}
		var list []notifyView
		h.DB.Table("notifications").
			Select("notifications.*, users.nickname AS actor_nickname, users.avatar AS actor_avatar, articles.title AS article_title, articles.slug AS article_slug").
			Joins("LEFT JOIN users ON users.id = notifications.actor_id").
			Joins("LEFT JOIN articles ON articles.id = notifications.article_id").
			Where("notifications.user_id = ?", u.ID).
			Order("notifications.created_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&list)

		// 拉取后统一标记已读
		h.DB.Model(&model.Notification{}).Where("user_id = ? AND is_read = ?", u.ID, false).Update("is_read", true)

		renderFront(c, "notifications", h.viewData(c, gin.H{
			"Title":         "我的通知",
			"Notifications": list,
			"Page":          page,
			"PageSize":      pageSize,
			"Total":         total,
			"HasNext":       int64(page*pageSize) < total,
			"HasPrev":       page > 1,
		}))
	}
}

func (h *Handler) resolveWallpaper(site model.SiteSetting) string {
	if !site.EnableWallpaper {
		return ""
	}
	if site.CustomWallpaper != "" {
		return site.CustomWallpaper
	}
	if site.WallpaperAPI != "" {
		return site.WallpaperAPI
	}
	if h.Cfg.Wallpaper.CustomURL != "" {
		return h.Cfg.Wallpaper.CustomURL
	}
	return h.Cfg.Wallpaper.API
}

// WallpaperProxy 解析 uapis 随机壁纸的最终直链返回给前端（上游 302 到具体图片文件）。
// 图片字节不过本服务器：前端拿到直链后由浏览器直连 CDN 加载（上游资产自带 7 天浏览器缓存），
// 这里只做重定向解析（上游无 CORS，浏览器自己读不到 Location）
// uapisCategory 是 uapis 支持的子分类。前端展示用 name，后端拼 URL 用 query。
// 只收录「302 直接落在 uapis 自己域名下」的分类：
// uapis 有些分类（pc_wallpaper / mobile_wallpaper / landscape / general_anime / ai_drawing）
// 会再跳一次到第三方站，那些第三方不稳定，实测 pc_wallpaper 和 ai_drawing 直接失败。
type uapisCategory struct {
	Key   string `json:"key"`   // 传给后端的值
	Name  string `json:"name"`  // 前端显示
	Query string `json:"query"` // 上游 query 串（不含 ?）
	// PCOnly / MobileOnly 用于设备过滤：acg 分 pc/mb 两个资源池
	PCOnly     bool `json:"pc_only"`
	MobileOnly bool `json:"mobile_only"`
}

var uapisCategories = []uapisCategory{
	{Key: "acg", Name: "动漫（按设备自动）"},
	{Key: "acg_pc", Name: "动漫 · 电脑", Query: "category=acg&type=pc", PCOnly: true},
	{Key: "acg_mb", Name: "动漫 · 手机", Query: "category=acg&type=mb", MobileOnly: true},
	{Key: "anime", Name: "混合动漫"},
	{Key: "bq", Name: "表情包 · 随机"},
	{Key: "bq_xiongmao", Name: "表情包 · 熊猫", Query: "category=bq&type=xiongmao"},
	{Key: "bq_maomao", Name: "表情包 · 猫猫", Query: "category=bq&type=maomao"},
	{Key: "bq_ikun", Name: "表情包 · ikun", Query: "category=bq&type=ikun"},
	{Key: "furry", Name: "福瑞 · 随机"},
	{Key: "furry_z4k", Name: "福瑞 · z4k", Query: "category=furry&type=z4k"},
	{Key: "furry_4k", Name: "福瑞 · 4k", Query: "category=furry&type=4k"},
}

// uapisQuery 按 key 找到对应 query；未知 key 回落到 acg（再按设备补 type）。
func uapisQuery(key, device string) string {
	for _, c := range uapisCategories {
		if c.Key == key {
			if c.Query != "" {
				return c.Query
			}
			// 不带子类型的分类：acg 需要按设备补 type，其他直接用 category
			if c.Key == "acg" {
				return "category=acg&type=" + device
			}
			return "category=" + c.Key
		}
	}
	return "category=acg&type=" + device
}

// wallpaperSources 可选的随机壁纸上游。全部是 302 跳转到图片直链的接口，
// 浏览器读不到跨域 302 的 Location，所以由服务端代取。
// category 参数只对 uapis 生效，其余源忽略。
var wallpaperSources = map[string]func(device, category string) string{
	"uapis": func(device, category string) string {
		return "https://uapis.cn/api/v1/random/image?" + uapisQuery(category, device)
	},
	// loliapi 的 pc/pe 路径本身就是按设备分好的，不用额外参数
	"loliapi": func(device, _ string) string {
		if device == "mb" {
			return "https://www.loliapi.com/acg/pe/"
		}
		return "https://www.loliapi.com/acg/pc/"
	},
	"alcy": func(device, _ string) string {
		if device == "mb" {
			return "https://t.alcy.cc/mp"
		}
		return "https://t.alcy.cc/pc"
	},
}

func (h *Handler) WallpaperProxy() gin.HandlerFunc {
	return func(c *gin.Context) {
		device := c.Query("device")
		if device != "mb" {
			device = "pc"
		}
		source := c.Query("source")
		category := c.Query("category") // 仅 uapis 用；非法值会被 uapisQuery 回落到 acg
		build, ok := wallpaperSources[source]
		if !ok {
			build = wallpaperSources["uapis"] // 未指定 / 非法值一律回落到默认源
		}
		upstream := build(device, category)
		client := &http.Client{
			Timeout: 10 * time.Second,
			// 不跟随重定向，直接读 302 的 Location
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		resp, err := client.Get(upstream)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"code": 1, "msg": "wallpaper upstream error"})
			return
		}
		defer resp.Body.Close()
		c.Header("Cache-Control", "no-store")
		if loc := resp.Header.Get("Location"); loc != "" && resp.StatusCode >= 300 && resp.StatusCode < 400 {
			// 部分源（如 t.alcy.cc）返回站内相对路径，前端拿到会当成自家路径 404，
			// 这里按上游请求地址补成绝对 URL。
			if strings.HasPrefix(loc, "/") {
				if base, err := url.Parse(upstream); err == nil {
					loc = base.Scheme + "://" + base.Host + loc
				}
			}
			c.JSON(200, gin.H{"code": 0, "msg": "ok", "data": gin.H{"url": loc}})
			return
		}
		if resp.StatusCode != http.StatusOK {
			c.JSON(http.StatusBadGateway, gin.H{"code": 1, "msg": fmt.Sprintf("wallpaper upstream status %d", resp.StatusCode)})
			return
		}
		// 兜底：上游直接 200 吐图（行为变化）时无直链可解析，返回上游地址本身
		c.JSON(200, gin.H{"code": 0, "msg": "ok", "data": gin.H{"url": upstream}})
	}
}

// AdminFetchImage 服务端下载外链图片（封面裁剪用：外链图浏览器 canvas 直读会被 CORS 污染）。仅管理员可用。
func (h *Handler) AdminFetchImage() gin.HandlerFunc {
	return func(c *gin.Context) {
		src := c.Query("src")
		if _, err := validatePublicURL(src); err != nil {
			c.String(http.StatusBadRequest, "invalid url")
			return
		}
		// 实际建立连接时再按解析结果校验 IP（防 DNS 重绑定），
		// 并且重定向的每一跳都要重新过同样的校验。
		client := &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				DialContext:           safePublicDialContext,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 10 * time.Second,
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects")
				}
				_, err := validatePublicURL(req.URL.String())
				return err
			},
		}
		resp, err := client.Get(src)
		if err != nil {
			c.String(http.StatusBadGateway, "fetch failed")
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			c.String(http.StatusBadGateway, "upstream status %d", resp.StatusCode)
			return
		}
		const maxImageBytes = 12 << 20
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
		if err != nil || len(data) == 0 || len(data) > maxImageBytes {
			c.String(http.StatusBadGateway, "image too large or unreadable")
			return
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
			cfg.Width > 20000 || cfg.Height > 20000 {
			c.String(http.StatusBadGateway, "not a valid image")
			return
		}
		var contentType string
		switch format {
		case "jpeg":
			contentType = "image/jpeg"
		case "png":
			contentType = "image/png"
		case "gif":
			contentType = "image/gif"
		case "webp":
			contentType = "image/webp"
		case "bmp":
			contentType = "image/bmp"
		default:
			c.String(http.StatusBadGateway, "unsupported image format")
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Type", contentType)
		c.Status(http.StatusOK)
		_, _ = c.Writer.Write(data)
	}
}

// validatePublicURL 校验 URL 协议、主机以及域名解析结果，拒绝内网/保留地址。
func validatePublicURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("invalid url")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return nil, errors.New("forbidden host")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isPrivateIP(ip) {
			return nil, errors.New("forbidden host")
		}
		return u, nil
	}
	addrs, err := net.DefaultResolver.LookupIP(context.Background(), "ip", host)
	if err != nil || len(addrs) == 0 {
		return nil, errors.New("cannot resolve host")
	}
	for _, ip := range addrs {
		if isPrivateIP(ip) {
			return nil, errors.New("forbidden host")
		}
	}
	return u, nil
}

// safePublicDialContext 在真正建连前解析并校验目标 IP，防止 DNS 重绑定绕过。
func safePublicDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = append(ips, ip)
	} else {
		addrs, lerr := net.DefaultResolver.LookupIP(ctx, "ip", host)
		if lerr != nil {
			return nil, lerr
		}
		ips = addrs
	}
	if len(ips) == 0 {
		return nil, errors.New("cannot resolve host")
	}
	for _, ip := range ips {
		if isPrivateIP(ip) {
			return nil, errors.New("forbidden host")
		}
	}
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	var lastErr error
	for _, ip := range ips {
		conn, derr := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if derr == nil {
			return conn, nil
		}
		lastErr = derr
	}
	return nil, lastErr
}

// Posts 文章列表页：网格卡片布局，支持分页与标签筛选
func (h *Handler) Posts() gin.HandlerFunc {
	return h.postsList("全部文章", "/posts", false)
}

// AIPosts AI 专区列表页：布局与 Posts 相同，只查 AI 作者的文章
func (h *Handler) AIPosts() gin.HandlerFunc {
	return h.postsList("AI 专区", "/ai", true)
}

// postsList 文章列表通用实现。
// aiOnly=false：排除 AI 作者文章；aiOnly=true：只查 AI 作者文章。
// basePath 用于模板里的分页链接，避免 AI 专区翻页跳回 /posts。
func (h *Handler) postsList(title, basePath string, aiOnly bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		const pageSize = 12
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		tagID := c.Query("tag")

		query := h.DB.Model(&model.Article{}).
			Where("status = ? AND pin_hidden = ?", model.ArticleStatusPublished, false)
		if tagID != "" {
			query = query.Joins("JOIN article_tags at ON at.article_id = articles.id").
				Where("at.tag_id = ?", tagID)
		}
		if aiOnly {
			query = service.OnlyAI(query)
		} else {
			// 全部文章不展示 AI 作者的文章（需求 2）
			query = service.ExcludeAI(query)
		}

		var total int64
		query.Count(&total)
		page = clampPage(page, total, pageSize)

		var articles []model.Article
		query.Select(articleCardCols).Preload("Tags").Preload("Author").
			Order("is_top DESC, pin_bottom ASC, published_at DESC, created_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)

		var tags []model.Tag
		h.DB.Order("name").Find(&tags)

		var tagName string
		if tagID != "" {
			for _, t := range tags {
				if strconv.Itoa(int(t.ID)) == tagID {
					tagName = t.Name
					break
				}
			}
		}

		site := h.loadSite()
		renderFront(c, "posts", h.viewData(c, gin.H{
			"Title":        title,
			"BasePath":     basePath,
			"IsAI":         aiOnly,
			"Articles":     articles,
			"Tags":         tags,
			"Total":        total,
			"Page":         page,
			"PageSize":     pageSize,
			"HasNext":      int64(page*pageSize) < total,
			"HasPrev":      page > 1,
			"FilterTag":    tagID,
			"TagName":      tagName,
			"DefaultCover": site.DefaultCover,
		}))
	}
}

// isPrivateIP 判断 IP 是否属于内网 / 保留地址段。
// 覆盖 IPv4 私有段、回环、链路本地、组播、未分配段，以及 IPv6 的回环、ULA、链路本地。
// 只做字符串前缀匹配会漏掉 IPv6 和 IPv4-mapped IPv6（::ffff:127.0.0.1），
// 这里统一用 net.IP 的语义判断。
func isPrivateIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	// IPv4-mapped IPv6（::ffff:a.b.c.d）要按 IPv4 判，否则 4in6 形式能绕过
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	// CGNAT 100.64.0.0/10，云内网常见
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return true
	}
	// 云厂商元数据服务常用地址，单独拦一道
	if ip.Equal(net.ParseIP("169.254.169.254")) {
		return true
	}
	return false
}
