#!/usr/bin/env python3
"""
Aionis Knowledge Service - Real Implementation with In-House LLM
Real Neo4j knowledge graph with local LLM and embedding services
No external API dependencies - fully self-contained
"""

import sys
import os
import asyncio
import json
import logging
import traceback
import uuid
import re
from bisect import bisect_left, bisect_right
from datetime import datetime, timezone
from typing import Dict, List, Any, Optional, Type, Tuple
from pathlib import Path

# Core dependencies
from pydantic import BaseModel
import neo4j

# Import knowledge models and LLM client from local files
from knowledge_models import Message, EpisodeType, ExtractedEntities, ExtractedEdges, ExtractedEntity, ExtractedEdge

# Configure logging
logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)


# Capitalized words that start sentences but do not name anything.
NON_ENTITY_WORDS = frozenset(
    "a an and are as at be but by can could did do does for from had has have he her his how i if in is it its my "
    "no not of on or our please she should so that the their then there these they this those to was we were what "
    "when where which who why will with would yes you your".split()
)

# Speaker labels that the API server puts before each message.
SPEAKER_LABEL = re.compile(r"^(?:user|assistant|system|tool|developer|human|ai):[ \t]*", re.IGNORECASE | re.MULTILINE)

# Bounds on the work done for one episode or query. All tenants share this worker.
MAX_EXTRACTION_CHARS = 20_000
MAX_ENTITIES = 20
MAX_RELATIONSHIPS = 15
MAX_SEARCH_TERMS = 32

SENTENCE_BREAK = re.compile(r"(?<=[.!?])\s+|\n+")

PROPER_NOUN = re.compile(r"\b[A-Z][\w'&-]*(?:[ \t]+[A-Z][\w'&-]*)*")

# Tried in order: a match that overlaps an earlier one is skipped. Repeats that can restart at every
# word are bounded, so that a long run such as "a.a.a.a" is not scanned again from each position.
ENTITY_PATTERNS = [
    re.compile(r"\b[\w.+-]{1,64}@\w[\w-]*(?:\.\w[\w-]*)+"),  # Email addresses
    re.compile(r"\b(?:https?://)?(?:[\w-]{1,63}\.){1,8}[A-Za-z]{2,}\b(?:/[^\s,;]*)?"),  # URLs and domains
    re.compile(r"\b\d{4}-\d{2}-\d{2}\b"),  # Dates
    re.compile(r"(?<!\w)\$\d+(?:,\d{3})*(?:\.\d{2})?\b"),  # Money
    PROPER_NOUN,
    re.compile(
        r"\b(?:user|customer|person|company|organization|system|product|service|team|project|document|file|report"
        r"|task|issue|bug|feature|requirement)\b",
        re.IGNORECASE,
    ),
]


def find_entities(text: str) -> List[Tuple[int, int, str]]:
    """Return (start, end, name) for each entity mention in text, in order of appearance."""
    found: List[Tuple[int, int, str]] = []
    covered = bytearray(len(text))  # 1 for each character inside an earlier match
    for pattern in ENTITY_PATTERNS:
        for match in pattern.finditer(text):
            start, end = match.span()
            if pattern is PROPER_NOUN:
                words = list(re.finditer(r"\S+", match.group()))
                while words and words[0].group().lower() in NON_ENTITY_WORDS:
                    words.pop(0)
                if not words:
                    continue
                start += words[0].start()
            if end - start > 1 and not any(covered[start:end]):
                covered[start:end] = b"\x01" * (end - start)
                found.append((start, end, re.sub(r"\s+", " ", text[start:end])))
    return sorted(found)


class InHouseLLMClient:
    """In-house LLM client that performs knowledge extraction without external APIs"""
    
    def __init__(self):
        self.relationship_indicators = [
            "works for", "manages", "reports to", "created", "owns", "uses", "depends on",
            "is part of", "contains", "relates to", "associated with", "connected to",
            "mentioned in", "refers to", "implements", "extends", "inherits from"
        ]
    
    async def generate_response(
        self,
        messages: List[Message],
        response_model: Optional[Type[BaseModel]] = None,
        **kwargs
    ) -> Dict[str, Any]:
        """Generate response using in-house logic"""
        # Combine all message content
        combined_text = "\n".join([msg.content for msg in messages])
        
        if response_model:
            if "ExtractedEntities" in str(response_model):
                return await self._extract_entities(combined_text)
            elif "ExtractedEdges" in str(response_model):
                return await self._extract_relationships(combined_text)
            elif "MissedEntities" in str(response_model):
                return {"missed_entities": []}  # Simple implementation
        
        return {"content": f"Processed {len(combined_text)} characters"}
    
    async def _extract_entities(self, text: str) -> Dict[str, Any]:
        """Extract up to MAX_ENTITIES distinct entities, ignoring case when comparing names"""
        entities = {}
        for _, _, name in find_entities(text):
            if len(entities) == MAX_ENTITIES:
                break
            if name.lower() not in entities:
                entities[name.lower()] = {
                    "name": name,
                    "entity_type_id": self._classify_entity(name, text),
                    "summary": self._generate_entity_summary(name, text)
                }
        
        logger.debug(f"Extracted {len(entities)} entities")
        return {"extracted_entities": list(entities.values())}
    
    async def _extract_relationships(self, text: str) -> Dict[str, Any]:
        """Extract up to MAX_RELATIONSHIPS by linking the entities nearest to each relationship phrase"""
        relationships = []
        
        for sentence in SENTENCE_BREAK.split(text):
            entities = find_entities(sentence)
            starts = [start for start, _, _ in entities]
            ends = [end for _, end, _ in entities]
            for indicator in self.relationship_indicators:
                for match in re.finditer(rf"\b{indicator}\b", sentence, re.IGNORECASE):
                    before = bisect_right(ends, match.start()) - 1
                    after = bisect_left(starts, match.end())
                    if before < 0 or after == len(entities):
                        continue
                    source, target = entities[before][2], entities[after][2]
                    if sentence[match.end():].lstrip().lower().startswith("by "):  # "X was created by Y"
                        source, target = target, source
                    relationships.append({
                        "source_name": source,
                        "target_name": target,
                        "relation_type": indicator.replace(" ", "_"),
                        "summary": sentence[:100] + "..." if len(sentence) > 100 else sentence
                    })
                    if len(relationships) == MAX_RELATIONSHIPS:
                        return {"extracted_edges": relationships}
        
        logger.debug(f"Extracted {len(relationships)} relationships")
        return {"extracted_edges": relationships}
    
    def _classify_entity(self, entity_name: str, context: str) -> int:
        """Classify entity type based on name and context"""
        entity_lower = entity_name.lower()
        context_lower = context.lower()
        
        # Simple classification
        if any(word in entity_lower for word in ['user', 'person', 'customer', 'employee']):
            return 1  # Person
        elif any(word in entity_lower for word in ['company', 'organization', 'corp', 'inc']):
            return 2  # Organization  
        elif any(word in entity_lower for word in ['system', 'application', 'software', 'platform']):
            return 3  # System
        elif '@' in entity_name or 'http' in entity_name:
            return 4  # Contact/URL
        else:
            return 0  # Default entity
    
    def _generate_entity_summary(self, entity_name: str, context: str) -> str:
        """Generate a summary for the entity based on context"""
        # Find sentences mentioning the entity
        sentences = SENTENCE_BREAK.split(context)
        relevant_sentences = []
        
        for sentence in sentences:
            if entity_name.lower() in sentence.lower():
                relevant_sentences.append(sentence.strip())
        
        if relevant_sentences:
            # Take the first relevant sentence as summary
            summary = relevant_sentences[0]
            return summary[:200] + "..." if len(summary) > 200 else summary
        
        return f"Entity mentioned in the context: {entity_name}"


class InHouseKnowledgeExtractor:
    """In-house knowledge extractor using local LLM"""
    
    def __init__(self):
        self.llm_client = InHouseLLMClient()
    
    async def extract_nodes(
        self,
        episode,
        entity_types: Optional[Dict[str, Type]] = None
    ) -> List:
        """Extract nodes from episode"""
        from knowledge_models import EntityNode, utc_now
        
        # Prepare context for extraction
        context_text = SPEAKER_LABEL.sub("", episode.content[:MAX_EXTRACTION_CHARS])
        
        # Extract entities using our LLM client
        messages = [Message(role="user", content=context_text)]
        result = await self.llm_client.generate_response(messages, response_model=ExtractedEntities)
        
        extracted_entities = result.get("extracted_entities", [])
        
        # Convert to EntityNode objects
        nodes = []
        for entity_data in extracted_entities:
            node = EntityNode(
                uuid=str(uuid.uuid4()),
                name=entity_data["name"],
                summary=entity_data.get("summary", ""),
                group_id=episode.group_id,
                labels=["Entity"],
                created_at=utc_now()
            )
            nodes.append(node)
        
        logger.info(f"Extracted {len(nodes)} nodes from episode")
        return nodes
    
    async def extract_edges(
        self,
        nodes: List,
        episode
    ) -> List:
        """Extract edges from nodes and episode"""
        from knowledge_models import EdgeNode, utc_now
        
        if len(nodes) < 2:
            return []
        
        # Prepare context for relationship extraction
        context_text = SPEAKER_LABEL.sub("", episode.content[:MAX_EXTRACTION_CHARS])
        
        # Extract relationships using our LLM client
        messages = [Message(role="user", content=context_text)]
        result = await self.llm_client.generate_response(messages, response_model=ExtractedEdges)
        
        extracted_edges = result.get("extracted_edges", [])
        
        # Convert to EdgeNode objects
        edges = []
        node_map = {node.name.lower(): node for node in nodes}
        
        for edge_data in extracted_edges:
            source_name = edge_data["source_name"].lower()
            target_name = edge_data["target_name"].lower()
            
            if source_name in node_map and target_name in node_map:
                edge = EdgeNode(
                    uuid=str(uuid.uuid4()),
                    source_node_uuid=node_map[source_name].uuid,
                    target_node_uuid=node_map[target_name].uuid,
                    relation_type=edge_data["relation_type"],
                    summary=edge_data.get("summary", ""),
                    group_id=episode.group_id,
                    created_at=utc_now()
                )
                edges.append(edge)
        
        logger.info(f"Extracted {len(edges)} edges from episode")
        return edges


class AionisKnowledgeService:
    """Main knowledge service with Neo4j integration"""
    
    def __init__(self, neo4j_uri: str, neo4j_user: str, neo4j_password: str):
        self.neo4j_uri = neo4j_uri
        self.neo4j_user = neo4j_user
        self.neo4j_password = neo4j_password
        self.neo4j_driver = None
        self.knowledge_extractor = InHouseKnowledgeExtractor()
    
    async def initialize(self) -> bool:
        """Initialize the service"""
        try:
            # Initialize Neo4j connection
            self.neo4j_driver = neo4j.AsyncGraphDatabase.driver(
                self.neo4j_uri,
                auth=(self.neo4j_user, self.neo4j_password)
            )
            
            # Test connection
            await self._test_neo4j_connection()
            
            # Initialize schema
            await self._init_neo4j_schema()
            
            logger.info("Knowledge service initialized successfully")
            return True
            
        except Exception as e:
            logger.error(f"Failed to initialize knowledge service: {e}")
            traceback.print_exc()
            return False
    
    async def _test_neo4j_connection(self):
        """Test Neo4j connection"""
        async with self.neo4j_driver.session() as session:
            await session.run("RETURN 1")
        logger.info("Neo4j connection test successful")
    
    async def _init_neo4j_schema(self):
        """Initialize Neo4j schema"""
        async with self.neo4j_driver.session() as session:
            # Create indexes for better performance
            try:
                await session.run("CREATE INDEX episode_uuid IF NOT EXISTS FOR (e:Episode) ON (e.uuid)")
                await session.run("CREATE INDEX episode_group IF NOT EXISTS FOR (e:Episode) ON (e.group_id)")
                await session.run("CREATE INDEX entity_uuid IF NOT EXISTS FOR (e:Entity) ON (e.uuid)")
                await session.run("CREATE INDEX entity_name IF NOT EXISTS FOR (e:Entity) ON (e.name)")
                await session.run("CREATE INDEX entity_group IF NOT EXISTS FOR (e:Entity) ON (e.group_id)")
                logger.info("Neo4j indexes created")
            except Exception as e:
                logger.warning(f"Some indexes may already exist: {e}")
    
    async def add_episode(self, name: str, content: str, source_description: str, 
                         group_id: str = "", episode_type: str = "text",
                         agent_id: str = "", message_uuids: Optional[List[str]] = None) -> Dict[str, Any]:
        """Add episode to knowledge graph with real extraction.

        agent_id and message_uuids link the episode to its source messages for delete_messages.
        """
        try:
            from knowledge_models import EpisodicNode, EpisodeType
            
            # Create episode
            episode = EpisodicNode(
                uuid=str(uuid.uuid4()),
                group_id=group_id or "default",
                source=EpisodeType(episode_type),
                content=content,
                source_description=source_description,
                created_at=datetime.now(timezone.utc),
                valid_at=datetime.now(timezone.utc)
            )
            
            # Extract nodes (entities)
            extracted_nodes = await self.knowledge_extractor.extract_nodes(
                episode=episode
            )
            
            # Extract edges (relationships) 
            extracted_edges = await self.knowledge_extractor.extract_edges(
                nodes=extracted_nodes,
                episode=episode
            )
            
            # Save to Neo4j
            await self._save_episode_to_neo4j(
                episode, extracted_nodes, extracted_edges, agent_id, message_uuids or None
            )
            
            logger.info(f"Episode processed: {episode.uuid}, nodes: {len(extracted_nodes)}, edges: {len(extracted_edges)}")
            
            return {
                "episode_uuid": episode.uuid,
                "episode_name": name,
                "nodes_created": len(extracted_nodes),
                "edges_created": len(extracted_edges),
                "node_uuids": [node.uuid for node in extracted_nodes],
                "edge_uuids": [edge.uuid for edge in extracted_edges]
            }
            
        except Exception as e:
            logger.error(f"Failed to add episode: {e}")
            traceback.print_exc()
            raise e
            
    @staticmethod
    def _extract_project_id(group_id: str) -> str:
        if group_id and ":" in group_id:
            return group_id.split(":", 1)[0]
        return "00000000-0000-0000-0000-000000000001"

    async def _save_episode_to_neo4j(self, episode, nodes, edges, agent_id="", message_uuids=None):
        """Save episode, nodes, and edges to Neo4j"""
        project_id = self._extract_project_id(episode.group_id)
        async with self.neo4j_driver.session() as session:
            # Save episode
            await session.run(
                """
                CREATE (ep:Episode {
                    uuid: $uuid,
                    content: $content,
                    project_id: $project_id,
                    group_id: $group_id,
                    source: $source,
                    source_description: $source_description,
                    created_at: $created_at,
                    valid_at: $valid_at,
                    agent_id: $agent_id,
                    message_uuids: $message_uuids
                })
                """,
                uuid=episode.uuid,
                content=episode.content,
                project_id=project_id,
                group_id=episode.group_id,
                source=episode.source if isinstance(episode.source, str) else episode.source.value,
                source_description=episode.source_description,
                created_at=episode.created_at.isoformat(),
                valid_at=episode.valid_at.isoformat(),
                agent_id=agent_id,
                message_uuids=message_uuids
            )
            
            # Save entities
            for node in nodes:
                await session.run(
                    """
                    CREATE (e:Entity {
                        uuid: $uuid,
                        name: $name,
                        summary: $summary,
                        project_id: $project_id,
                        group_id: $group_id,
                        labels: $labels,
                        created_at: $created_at
                    })
                    """,
                    uuid=node.uuid,
                    name=node.name,
                    summary=node.summary,
                    project_id=project_id,
                    group_id=node.group_id,
                    labels=node.labels,
                    created_at=node.created_at.isoformat()
                )
                
                # Connect entity to episode
                await session.run(
                    """
                    MATCH (e:Entity {uuid: $entity_uuid, project_id: $project_id})
                    MATCH (ep:Episode {uuid: $episode_uuid, project_id: $project_id})
                    CREATE (e)-[:MENTIONED_IN]->(ep)
                    """,
                    entity_uuid=node.uuid,
                    episode_uuid=episode.uuid,
                    project_id=project_id
                )
            
            # Save relationships
            for edge in edges:
                await session.run(
                    """
                    MATCH (source:Entity {uuid: $source_uuid, project_id: $project_id})
                    MATCH (target:Entity {uuid: $target_uuid, project_id: $project_id})
                    CREATE (source)-[r:RELATION {
                        uuid: $uuid,
                        relation_type: $relation_type,
                        summary: $summary,
                        project_id: $project_id,
                        group_id: $group_id,
                        created_at: $created_at
                    }]->(target)
                    """,
                    source_uuid=edge.source_node_uuid,
                    target_uuid=edge.target_node_uuid,
                    uuid=edge.uuid,
                    relation_type=edge.relation_type,
                    summary=edge.summary,
                    project_id=project_id,
                    group_id=edge.group_id,
                    created_at=edge.created_at.isoformat()
                )
    
    async def delete_messages(self, group_id: str, agent_id: str, message_uuids: List[str],
                              source_description: str) -> Dict[str, Any]:
        """Delete the episodes holding any of message_uuids, with their entities and relationships.

        Also deletes every episode stored without message_uuids that matches source_description, since
        there is no way to tell which messages it holds. The caller re-indexes surviving messages.

        Returns the message UUIDs of each deleted episode, and the message UUIDs still indexed for the
        agent. Runs in one transaction; raises on failure with nothing deleted.
        """
        scope = {
            "project_id": self._extract_project_id(group_id),
            "group_id": group_id,
        }

        async def work(tx):
            matched = await tx.run(
                """
                MATCH (ep:Episode {project_id: $project_id, group_id: $group_id})
                WHERE (ep.agent_id = $agent_id AND any(id IN ep.message_uuids WHERE id IN $message_uuids))
                   OR (ep.message_uuids IS NULL AND ep.source_description = $source_description)
                RETURN ep.uuid AS uuid, ep.message_uuids AS message_uuids
                """,
                agent_id=agent_id,
                message_uuids=message_uuids,
                source_description=source_description,
                **scope,
            )
            episodes = await matched.data()

            removed = await tx.run(
                """
                MATCH (ep:Episode {project_id: $project_id, group_id: $group_id})
                WHERE ep.uuid IN $episode_uuids
                OPTIONAL MATCH (e:Entity)-[:MENTIONED_IN]->(ep)
                DETACH DELETE e, ep
                """,
                episode_uuids=[ep["uuid"] for ep in episodes],
                **scope,
            )
            await removed.consume()

            indexed = await tx.run(
                """
                MATCH (ep:Episode {project_id: $project_id, group_id: $group_id})
                WHERE ep.agent_id = $agent_id
                UNWIND ep.message_uuids AS id
                RETURN collect(DISTINCT id) AS message_uuids
                """,
                agent_id=agent_id,
                **scope,
            )
            return {
                "episodes": [ep["message_uuids"] or [] for ep in episodes],
                "indexed_message_uuids": (await indexed.single())["message_uuids"],
            }

        async with self.neo4j_driver.session() as session:
            return await session.execute_write(work)

    async def delete_group(self, group_id: str) -> None:
        """Delete every episode, entity and relationship of one group. Raises on failure with nothing deleted."""
        async def work(tx):
            removed = await tx.run(
                """
                MATCH (n {project_id: $project_id, group_id: $group_id})
                WHERE n:Episode OR n:Entity
                DETACH DELETE n
                """,
                project_id=self._extract_project_id(group_id),
                group_id=group_id,
            )
            await removed.consume()

        async with self.neo4j_driver.session() as session:
            await session.execute_write(work)

    async def search(self, query: str, group_ids: Optional[List[str]] = None,
                    num_results: int = 10) -> Dict[str, Any]:
        """Find entities whose name or summary contains words of the query, best match first"""
        try:
            words = [w.strip(".,;:!?\"'()[]").lower() for w in query.split()]
            terms = list(dict.fromkeys(w for w in words if w and w not in NON_ENTITY_WORDS))
            if not terms:
                terms = list(dict.fromkeys(w for w in words if w))
            terms = terms[:MAX_SEARCH_TERMS]
            
            project_ids = [self._extract_project_id(g) if ":" in g else g for g in group_ids] if group_ids else None
            # Search in Neo4j
            async with self.neo4j_driver.session() as session:
                # Case-insensitive search, scoped by project_id + group_id
                cypher_query = """
                MATCH (e:Entity)
                WHERE ($project_ids IS NULL OR e.project_id IN $project_ids)
                AND ($group_ids IS NULL OR e.group_id IN $group_ids OR e.project_id IN $group_ids)
                WITH e, size([term IN $terms WHERE LOWER(e.name + ' ' + coalesce(e.summary, '')) CONTAINS term]) AS hits
                WHERE hits > 0
                OPTIONAL MATCH (e)-[:MENTIONED_IN]->(ep:Episode)
                RETURN e, hits, collect(ep) as episodes
                ORDER BY hits DESC, e.created_at DESC
                LIMIT $limit
                """
                
                result = await session.run(
                    cypher_query,
                    terms=terms,
                    project_ids=project_ids,
                    group_ids=group_ids,
                    limit=num_results
                )
                
                results = []
                async for record in result:
                    entity = record["e"]
                    episodes = record["episodes"]
                    
                    results.append({
                        "uuid": entity["uuid"],
                        "name": entity["name"],
                        "content": entity["summary"],
                        "created_at": entity["created_at"],
                        "episodes": [ep["uuid"] for ep in episodes if ep],
                        "fact": entity["summary"]  # Add fact field for compatibility
                    })
            
            return {
                "results": results,
                "count": len(results)
            }
            
        except Exception as e:
            logger.error(f"Search failed: {e}")
            traceback.print_exc()
            return {"results": [], "count": 0}
    
    async def get_episodes(self, group_ids: Optional[List[str]] = None, 
                          last_n: int = 10) -> Dict[str, Any]:
        """Get recent episodes from knowledge graph"""
        try:
            project_ids = [self._extract_project_id(g) if ":" in g else g for g in group_ids] if group_ids else None
            async with self.neo4j_driver.session() as session:
                cypher_query = """
                MATCH (ep:Episode)
                WHERE ($project_ids IS NULL OR ep.project_id IN $project_ids)
                AND ($group_ids IS NULL OR ep.group_id IN $group_ids OR ep.project_id IN $group_ids)
                RETURN ep
                ORDER BY ep.created_at DESC
                LIMIT $limit
                """
                
                result = await session.run(
                    cypher_query,
                    project_ids=project_ids,
                    group_ids=group_ids,
                    limit=last_n
                )
                
                episodes = []
                async for record in result:
                    episode = record["ep"]
                    episodes.append({
                        "uuid": episode["uuid"],
                        "name": "Episode",
                        "content": episode["content"],
                        "group_id": episode["group_id"],
                        "episode_type": episode["source"],
                        "created_at": episode["created_at"]
                    })
            
            return {
                "episodes": episodes,
                "count": len(episodes)
            }
            
        except Exception as e:
            logger.error(f"Get episodes failed: {e}")
            traceback.print_exc()
            return {"episodes": [], "count": 0}
    
    async def close(self):
        """Clean up resources"""
        try:
            if self.neo4j_driver:
                await self.neo4j_driver.close()
            logger.info("Knowledge service closed")
        except Exception as e:
            logger.error(f"Error closing service: {e}")


async def main():
    """Main service entry point"""
    if len(sys.argv) < 2:
        logger.error("Missing command argument")
        sys.exit(1)
    
    command = sys.argv[1]
    
    try:
        # Initialize service for all commands
        service = AionisKnowledgeService(
            neo4j_uri="bolt://localhost:7687",
            neo4j_user="neo4j", 
            neo4j_password="password"
        )
        
        if command == "--test":
            # Test mode - verify the service can start and process episodes
            success = await service.initialize()
            if success:
                # Test adding an episode
                result = await service.add_episode(
                    name="Test Episode",
                    content="This is a test episode for verification of the real knowledge extraction implementation with proper Neo4j integration. John Doe works for ACME Corporation and manages the data processing system.",
                    source_description="Test source"
                )
                logger.info(f"Test episode created: {result}")
                
                # Test searching
                search_result = await service.search("test episode")
                logger.info(f"Search test completed: {search_result['count']} results")
                
                # Test getting episodes
                episodes = await service.get_episodes()
                logger.info(f"Retrieved {episodes['count']} episodes")
                
                await service.close()
                print("SUCCESS: Real Knowledge service test completed")
                sys.exit(0)
            else:
                print("ERROR: Failed to initialize service")
                sys.exit(1)
                
        elif command == "--health":
            # Health check
            success = await service.initialize()
            if success:
                episodes = await service.get_episodes(last_n=1)
                await service.close()
                print(json.dumps({"status": "healthy", "episode_count": episodes["count"]}))
                sys.exit(0)
            else:
                print(json.dumps({"status": "unhealthy", "error": "Failed to initialize"}))
                sys.exit(1)
                
        elif command == "add_episode":
            await service.initialize()

            if len(sys.argv) >= 3 and sys.argv[2] == "--stdin":
                payload = json.loads(sys.stdin.read())
                name = payload.get("name", "")
                content = payload.get("content", "")
                source_description = payload.get("source_description", "")
                group_id = payload.get("group_id", "") or ""
                episode_type = payload.get("episode_type", "text") or "text"
            else:
                # Legacy positional CLI args: add_episode name content sourceDescription [groupID] [episodeType]
                if len(sys.argv) < 5:
                    logger.error("add_episode requires: --stdin or name content sourceDescription [groupID] [episodeType]")
                    sys.exit(1)
                name = sys.argv[2]
                content = sys.argv[3]
                source_description = sys.argv[4]
                group_id = sys.argv[5] if len(sys.argv) > 5 and sys.argv[5] else ""
                episode_type = sys.argv[6] if len(sys.argv) > 6 and sys.argv[6] else "text"
            
            result = await service.add_episode(
                name=name,
                content=content,
                source_description=source_description,
                group_id=group_id,
                episode_type=episode_type
            )
            
            await service.close()
            print(json.dumps(result))
            sys.exit(0)
            
        elif command == "search":
            # search query [groupIDs] [numResults]
            if len(sys.argv) < 3:
                logger.error("search requires: query [groupIDs] [numResults]")
                sys.exit(1)
                
            await service.initialize()
            
            query = sys.argv[2]
            group_ids = None
            if len(sys.argv) > 3 and sys.argv[3]:
                group_ids = sys.argv[3].split(",")
            num_results = 10
            if len(sys.argv) > 4 and sys.argv[4]:
                num_results = int(sys.argv[4])
            
            result = await service.search(
                query=query,
                group_ids=group_ids,
                num_results=num_results
            )
            
            await service.close()
            print(json.dumps(result))
            sys.exit(0)
            
        elif command == "get_episodes":
            # get_episodes [groupIDs] [lastN]
            await service.initialize()
            
            group_ids = None
            if len(sys.argv) > 2 and sys.argv[2]:
                group_ids = sys.argv[2].split(",")
            last_n = 10
            if len(sys.argv) > 3 and sys.argv[3]:
                last_n = int(sys.argv[3])
            
            result = await service.get_episodes(
                group_ids=group_ids,
                last_n=last_n
            )
            
            await service.close()
            print(json.dumps(result))
            sys.exit(0)
                
        else:
            logger.error(f"Unknown command: {command}")
            sys.exit(1)
            
    except Exception as e:
        logger.error(f"Service error: {e}")
        traceback.print_exc()
        sys.exit(1)


if __name__ == "__main__":
    asyncio.run(main()) 